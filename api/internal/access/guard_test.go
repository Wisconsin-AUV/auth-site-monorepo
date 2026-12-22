package access_test

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/group"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/invite"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/user"
)

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	q    *db.Queries
	id   uuid.UUID
	// made has the IDs of the people this test made.
	made    map[string]bool
	access  *access.Service
	groups  *group.Service
	users   *user.Service
	invites *invite.Service
}

func newSite(t *testing.T) site {
	t.Helper()
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	s := site{
		t: t, pool: pool, q: db.New(pool), made: map[string]bool{},
		access: access.NewService(pool), groups: group.NewService(pool), users: user.NewService(pool, nil),
		invites: invite.NewService(pool, func() invite.Options { return invite.Options{} }),
	}
	app, err := s.q.LockInternalApp(t.Context())
	s.must(err)
	s.id = app.ID
	return s
}

func (s site) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s site) user() db.User {
	s.t.Helper()
	name := "t" + rand.Text()[:16]
	u, err := s.q.CreateUser(s.t.Context(), db.CreateUserParams{Name: name, Username: name, Email: name + "@wisc.edu"})
	s.must(err)
	s.t.Cleanup(func() { _, _ = s.q.DeleteUser(context.Background(), u.ID) })
	s.made[u.ID.String()] = true
	return u
}

func (s site) admin() db.User {
	s.t.Helper()
	u := s.user()
	_, err := access.SetSiteRole(s.t.Context(), s.q, u, access.RoleAdmin)
	s.must(err)
	return u
}

// group gives its members role on this site, or nothing if role is empty.
func (s site) group(role string, members ...db.User) string {
	s.t.Helper()
	g, err := s.q.CreateGroup(s.t.Context(), db.CreateGroupParams{Name: "Leads " + rand.Text()})
	s.must(err)
	s.t.Cleanup(func() { _ = s.q.DeleteGroup(context.Background(), g.ID) })
	for _, u := range members {
		_, err := s.q.AddGroupMember(s.t.Context(), db.AddGroupMemberParams{GroupID: g.ID, UserID: u.ID})
		s.must(err)
	}
	if role != "" {
		s.must(s.setGroup(s.t.Context(), g.ID.String(), role))
	}
	return g.ID.String()
}

func (s site) setGroup(ctx context.Context, group, role string) error {
	_, err := s.access.SetGroupAccess(ctx, &authv1.SetGroupAccessRequest{
		AppId: s.id.String(), GroupId: group, Allowed: true, RoleKey: role,
	})
	return err
}

func (s site) setOwn(ctx context.Context, u db.User, own *authv1.OwnAccess) error {
	_, err := s.access.SetUserAccess(ctx, &authv1.SetUserAccessRequest{AppId: s.id.String(), UserId: u.ID.String(), Own: own})
	return err
}

func (s site) add(ctx context.Context, group string, u db.User) error {
	_, err := s.groups.AddGroupMembers(ctx, &authv1.AddGroupMembersRequest{GroupId: group, UserIds: []string{u.ID.String()}})
	return err
}

func (s site) invite(ctx context.Context, groups ...string) error {
	res, err := s.invites.CreateInvite(ctx, &authv1.CreateInviteRequest{MaxUses: 1, ExpiresInHours: 1, GroupIds: groups})
	if err == nil {
		s.t.Cleanup(func() {
			_, _ = s.pool.Exec(context.Background(), `DELETE FROM invites WHERE id = $1`, res.GetInvite().GetId())
		})
	}
	return err
}

// grants is ListAdminGrants without the ones other tests are making in the
// same database.
func (s site) grants(me db.User) []string {
	s.t.Helper()
	ids, err := s.q.ListAdminGrants(s.t.Context())
	s.must(err)
	var invites []string
	s.must(s.pool.QueryRow(s.t.Context(), `SELECT coalesce(array_agg(id::text), '{}') FROM invites WHERE created_by = $1`, me.ID).Scan(&invites))
	ids = slices.DeleteFunc(ids, func(id string) bool { return !s.made[id] && !slices.Contains(invites, id) })
	slices.Sort(ids)
	return ids
}

func asksToConfirm(err error) bool {
	var cerr *connect.Error
	if !errors.As(err, &cerr) || cerr.Code() != connect.CodeFailedPrecondition || len(cerr.Details()) != 1 {
		return false
	}
	v, err := cerr.Details()[0].Value()
	_, ok := v.(*authv1.ConfirmationRequired)
	return err == nil && ok
}

var (
	asAdmin = &authv1.OwnAccess{Allowed: true, RoleKeys: []string{access.RoleAdmin}}
	asUser  = &authv1.OwnAccess{Allowed: true, RoleKeys: []string{access.RoleUser}}
)

func TestOldSessionCantMakeAnAdmin(t *testing.T) {
	s := newSite(t)
	me := s.admin()
	old := auth.WithSession(auth.WithSite(t.Context(), auth.AccountSite),
		auth.Session{User: me, Admin: true, SignedInAt: time.Now().Add(-time.Hour)})
	fresh := auth.WithSession(old, auth.Session{
		User: me, Admin: true, SignedInAt: time.Now().Add(-time.Hour), ConfirmedAt: time.Now(),
	})
	// Each sets up on its own, then returns the call that makes an admin.
	for name, route := range map[string]func() func(context.Context) error{
		"their own role": func() func(context.Context) error {
			u := s.user()
			return func(ctx context.Context) error { return s.setOwn(ctx, u, asAdmin) }
		},
		"dropping a setting that hid their group's role": func() func(context.Context) error {
			u := s.user()
			s.group(access.RoleAdmin, u)
			s.must(s.setOwn(t.Context(), u, asUser))
			return func(ctx context.Context) error { return s.setOwn(ctx, u, nil) }
		},
		"their group's role": func() func(context.Context) error {
			g := s.group("", s.user())
			return func(ctx context.Context) error { return s.setGroup(ctx, g, access.RoleAdmin) }
		},
		"a new group member": func() func(context.Context) error {
			g, u := s.group(access.RoleAdmin), s.user()
			return func(ctx context.Context) error { return s.add(ctx, g, u) }
		},
		"reactivating one": func() func(context.Context) error {
			u := s.admin()
			_, err := s.q.SetUserDisabled(t.Context(), db.SetUserDisabledParams{ID: u.ID, Disabled: true})
			s.must(err)
			return func(ctx context.Context) error {
				_, err := s.users.ReactivateUser(ctx, &authv1.ReactivateUserRequest{Id: u.ID.String()})
				return err
			}
		},
		"an invite to their group": func() func(context.Context) error {
			g := s.group(access.RoleAdmin)
			return func(ctx context.Context) error { return s.invite(ctx, s.group(""), g) }
		},
		"the group of an open invite": func() func(context.Context) error {
			g := s.group("")
			s.must(s.invite(fresh, g))
			return func(ctx context.Context) error { return s.setGroup(ctx, g, access.RoleAdmin) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			call := route()
			before := s.grants(me)
			if err := call(old); !asksToConfirm(err) {
				t.Errorf("err = %v", err)
			}
			if !slices.Equal(before, s.grants(me)) {
				t.Error("the refused change was saved")
			}
			if err := call(fresh); err != nil {
				t.Fatal(err)
			}
			if after := s.grants(me); len(after) != len(before)+1 {
				t.Errorf("%d admins and invites, want %d", len(after), len(before)+1)
			}
		})
	}
}

func TestOldSessionCanDoTheRest(t *testing.T) {
	s := newSite(t)
	old := auth.WithSession(auth.WithSite(t.Context(), auth.AccountSite),
		auth.Session{User: s.admin(), Admin: true, SignedInAt: time.Now().Add(-time.Hour)})
	u, other := s.user(), s.admin()
	leads := s.group(access.RoleAdmin, other)
	for _, tt := range []struct {
		name string
		call func() error
	}{
		{"give a lower role", func() error { return s.setOwn(old, u, asUser) }},
		{"join a group overridden by their own role", func() error { return s.add(old, leads, u) }},
		{"save an admin's role again", func() error { return s.setOwn(old, other, asAdmin) }},
		{"take an admin's role away", func() error { return s.setOwn(old, other, asUser) }},
		{"join an ordinary group", func() error { return s.add(old, s.group(access.RoleUser), u) }},
		{"invite without an admin group", func() error { return s.invite(old, s.group(access.RoleUser)) }},
	} {
		err := tt.call()
		// Other packages' tests make admins in the same database, which can
		// look like this change did it.
		for range 3 {
			if asksToConfirm(err) {
				err = tt.call()
			}
		}
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

func TestExpiringInviteCantMakeAnAdmin(t *testing.T) {
	s := newSite(t)
	me := s.admin()
	old := auth.WithSession(auth.WithSite(t.Context(), auth.AccountSite),
		auth.Session{User: me, Admin: true, SignedInAt: time.Now().Add(-time.Hour)})
	g := s.group("")
	s.must(s.invite(old, g))

	// Someone signs up with the invite, which expires before they're done.
	tx, err := s.pool.Begin(t.Context())
	s.must(err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	q := db.New(tx)
	var hash []byte
	s.must(s.pool.QueryRow(t.Context(), `SELECT token_hash FROM invites WHERE created_by = $1`, me.ID).Scan(&hash))
	inv, err := q.UseInvite(t.Context(), hash)
	s.must(err)
	name := "t" + rand.Text()[:16]
	u, err := q.CreateUser(t.Context(), db.CreateUserParams{Name: name, Username: name, Email: name + "@wisc.edu"})
	s.must(err)
	t.Cleanup(func() { _, _ = s.q.DeleteUser(context.Background(), u.ID) })
	_, err = q.JoinInviteGroups(t.Context(), db.JoinInviteGroupsParams{InviteID: inv.ID, UserID: u.ID})
	s.must(err)
	_, err = tx.Exec(t.Context(), `UPDATE invites SET expires_at = now() WHERE id = $1`, inv.ID)
	s.must(err)

	done := make(chan error, 1)
	go func() { done <- s.setGroup(old, g, access.RoleAdmin) }()
	select {
	case err := <-done:
		t.Fatalf("didn't wait for the sign-up: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	s.must(tx.Commit(t.Context()))
	if err := <-done; !asksToConfirm(err) {
		t.Errorf("err = %v", err)
	}
	if admin, err := s.q.IsAdmin(t.Context(), u.ID); err != nil || admin {
		t.Errorf("admin = %v, err = %v", admin, err)
	}
}

func TestInvitesEndWithTheirAdmin(t *testing.T) {
	s := newSite(t)
	boss := auth.WithSession(auth.WithSite(t.Context(), auth.AccountSite),
		auth.Session{User: s.admin(), Admin: true, SignedInAt: time.Now()})
	for name, end := range map[string]func(u db.User, leads string) error{
		"losing the role": func(u db.User, _ string) error { return s.setOwn(boss, u, asUser) },
		"leaving the group that gave it": func(u db.User, leads string) error {
			s.must(s.setOwn(boss, u, nil))
			_, err := s.groups.RemoveGroupMember(boss, &authv1.RemoveGroupMemberRequest{GroupId: leads, UserId: u.ID.String()})
			return err
		},
		"being deactivated": func(u db.User, _ string) error {
			_, err := s.users.DeactivateUser(boss, &authv1.DeactivateUserRequest{Id: u.ID.String()})
			return err
		},
		"being deleted": func(u db.User, _ string) error {
			_, err := s.users.DeleteUser(boss, &authv1.DeleteUserRequest{Id: u.ID.String()})
			return err
		},
		"the command line": func(u db.User, _ string) error {
			_, err := access.SetSiteRole(t.Context(), s.q, u, access.RoleUser)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			u := s.admin()
			leads := s.group(access.RoleAdmin, u)
			s.must(s.invite(auth.WithSession(boss, auth.Session{User: u, Admin: true, SignedInAt: time.Now()}), s.group("")))
			var id string
			s.must(s.pool.QueryRow(t.Context(), `SELECT id::text FROM invites WHERE created_by = $1`, u.ID).Scan(&id))
			s.must(end(u, leads))
			var revoked bool
			var entries int
			s.must(s.pool.QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL,
				(SELECT count(*) FROM audit_log WHERE action = 'invite.revoke' AND target_id = $1)
				FROM invites WHERE id::text = $1`, id).Scan(&revoked, &entries))
			if !revoked || entries != 1 {
				t.Errorf("revoked = %v with %d audit entries", revoked, entries)
			}
		})
	}
}
