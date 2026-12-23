package group

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

func testPool(t *testing.T) *pgxpool.Pool {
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
	return pool
}

func testAdmin(t *testing.T, q *db.Queries) (db.User, context.Context) {
	t.Helper()
	name := "t" + rand.Text()[:16]
	u, err := q.CreateUser(t.Context(), db.CreateUserParams{Name: name, Username: name, Email: name + "@wisc.edu"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = q.DeleteUser(context.Background(), u.ID) })
	if _, err := access.SetSiteRole(t.Context(), q, u, access.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	return u, auth.WithUser(t.Context(), u)
}

func testGroup(ctx context.Context, t *testing.T, s *Service) (id, name string) {
	t.Helper()
	res, err := s.CreateGroup(ctx, &authv1.CreateGroupRequest{Name: " Leads " + rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	id, name = res.GetGroup().GetId(), res.GetGroup().GetName()
	t.Cleanup(func() { _ = s.q.DeleteGroup(context.Background(), uuid.MustParse(id)) })
	return id, name
}

func wantCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != want {
		t.Errorf("err = %v, want %v", err, want)
	}
}

func TestGroups(t *testing.T) {
	pool := testPool(t)
	s := NewService(pool)
	me, ctx := testAdmin(t, s.q)
	id, name := testGroup(ctx, t, s)
	other, _ := testGroup(ctx, t, s)

	_, err := s.CreateGroup(ctx, &authv1.CreateGroupRequest{Name: strings.ToUpper(name)})
	wantCode(t, err, connect.CodeAlreadyExists)
	_, err = s.UpdateGroup(ctx, &authv1.UpdateGroupRequest{Id: other, Name: name})
	wantCode(t, err, connect.CodeAlreadyExists)

	// One wrong ID adds nobody.
	_, err = s.AddGroupMembers(ctx, &authv1.AddGroupMembersRequest{GroupId: id, UserIds: []string{me.ID.String(), uuid.NewString()}})
	wantCode(t, err, connect.CodeNotFound)
	for i, want := range []int{0, 1, 1, 0} {
		switch i {
		case 1, 2:
			_, err = s.AddGroupMembers(ctx, &authv1.AddGroupMembersRequest{GroupId: id, UserIds: []string{me.ID.String()}})
		case 3:
			_, err = s.RemoveGroupMember(ctx, &authv1.RemoveGroupMemberRequest{GroupId: id, UserId: me.ID.String()})
		}
		if i > 0 && err != nil {
			t.Fatal(err)
		}
		g, err := s.GetGroup(ctx, &authv1.GetGroupRequest{Id: id})
		if err != nil {
			t.Fatal(err)
		}
		if len(g.GetMembers()) != want {
			t.Errorf("step %d: %d members, want %d", i, len(g.GetMembers()), want)
		}
		list, err := s.ListGroups(ctx, &authv1.ListGroupsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range list.GetGroups() {
			wantListed := 0
			switch l.GetGroup().GetId() {
			case id:
				wantListed = want
			case other:
			default:
				continue
			}
			if len(l.GetMembers()) != wantListed || int(l.GetMemberCount()) != wantListed {
				t.Errorf("step %d: %s lists %d members and counts %d, want %d",
					i, l.GetGroup().GetName(), len(l.GetMembers()), l.GetMemberCount(), wantListed)
			}
		}
	}
	var n int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'group.member_%' AND target_id = $1`, me.ID.String()).Scan(&n)
	if err != nil || n != 2 {
		t.Errorf("%d membership changes audited, want 2: %v", n, err)
	}
}

func TestLastWayToBeAdminCantBeRemoved(t *testing.T) {
	pool := testPool(t)
	s, a := NewService(pool), access.NewService(pool)
	me, ctx := testAdmin(t, s.q)
	id, _ := testGroup(ctx, t, s)
	site, err := s.q.LockInternalApp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetGroupAccess(ctx, &authv1.SetGroupAccessRequest{
		AppId: site.ID.String(), GroupId: id, Allowed: true, RoleKey: access.RoleAdmin,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddGroupMembers(ctx, &authv1.AddGroupMembersRequest{GroupId: id, UserIds: []string{me.ID.String()}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetUserAccess(ctx, &authv1.SetUserAccessRequest{AppId: site.ID.String(), UserId: me.ID.String()}); err != nil {
		t.Fatal(err)
	}

	_, err = s.RemoveGroupMember(ctx, &authv1.RemoveGroupMemberRequest{GroupId: id, UserId: me.ID.String()})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = s.DeleteGroup(ctx, &authv1.DeleteGroupRequest{Id: id})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if admin, err := s.q.IsAdmin(ctx, me.ID); err != nil || !admin {
		t.Errorf("a refused change went through: %v", err)
	}
}
