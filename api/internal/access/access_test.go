package access

import (
	"context"
	"crypto/rand"
	"os"
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

type fixture struct {
	t    *testing.T
	pool *pgxpool.Pool
	q    *db.Queries
	s    *Service
}

func newFixture(t *testing.T) fixture {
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
	return fixture{t, pool, db.New(pool), NewService(pool)}
}

func (f fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) wantCode(err error, want connect.Code) {
	f.t.Helper()
	if connect.CodeOf(err) != want {
		f.t.Errorf("err = %v, want %v", err, want)
	}
}

func (f fixture) user() db.User {
	f.t.Helper()
	name := "t" + rand.Text()[:16]
	u, err := f.q.CreateUser(f.t.Context(), db.CreateUserParams{Name: name, Username: name, Email: name + "@wisc.edu"})
	f.must(err)
	f.t.Cleanup(func() { _, _ = f.q.DeleteUser(context.Background(), u.ID) })
	return u
}

func (f fixture) group(members ...db.User) uuid.UUID {
	f.t.Helper()
	g, err := f.q.CreateGroup(f.t.Context(), db.CreateGroupParams{Name: rand.Text()})
	f.must(err)
	f.t.Cleanup(func() { _ = f.q.DeleteGroup(context.Background(), g.ID) })
	for _, u := range members {
		_, err := f.q.AddGroupMember(f.t.Context(), db.AddGroupMemberParams{GroupID: g.ID, UserID: u.ID})
		f.must(err)
	}
	return g.ID
}

// app makes an app with the roles low, mid, and high.
func (f fixture) app(open bool) uuid.UUID {
	f.t.Helper()
	a, err := f.q.CreateApp(f.t.Context(), db.CreateAppParams{Name: "Krill", Open: open})
	f.must(err)
	f.t.Cleanup(func() { _ = f.q.DeleteApp(context.Background(), a.ID) })
	for i, key := range []string{"low", "mid", "high"} {
		f.must(f.q.SaveAppRole(f.t.Context(), db.SaveAppRoleParams{
			AppID: a.ID, Key: key, Label: key, Permissions: []string{}, Position: int32(i),
		}))
	}
	return a.ID
}

func (f fixture) site() uuid.UUID {
	f.t.Helper()
	a, err := f.q.LockInternalApp(f.t.Context())
	f.must(err)
	return a.ID
}

func (f fixture) setOwn(ctx context.Context, app uuid.UUID, u db.User, own *authv1.OwnAccess) error {
	f.t.Helper()
	_, err := f.s.SetUserAccess(ctx, &authv1.SetUserAccessRequest{AppId: app.String(), UserId: u.ID.String(), Own: own})
	return err
}

func (f fixture) setGroup(ctx context.Context, app, group uuid.UUID, allowed bool, role string) error {
	f.t.Helper()
	_, err := f.s.SetGroupAccess(ctx, &authv1.SetGroupAccessRequest{
		AppId: app.String(), GroupId: group.String(), Allowed: allowed, RoleKey: role,
	})
	return err
}

// admin is someone who may call the services, with their context.
func (f fixture) admin() (db.User, context.Context) {
	f.t.Helper()
	u := f.user()
	_, err := SetSiteRole(f.t.Context(), f.q, u, RoleAdmin)
	f.must(err)
	return u, auth.WithUser(f.t.Context(), u)
}

// Every combination of what can decide someone's access, against the rules
// written out as plainly as possible.
func TestFirstMatchWins(t *testing.T) {
	f := newFixture(t)
	_, ctx := f.admin()
	owns := map[string]*authv1.OwnAccess{
		"nothing":   nil,
		"no access": {},
		"no role":   {Allowed: true},
		"roles":     {Allowed: true, RoleKeys: []string{"mid", "low"}},
	}
	groups := map[string][]string{
		"none":     nil,
		"no role":  {""},
		"one":      {"mid"},
		"several":  {"high", "low", "high", ""},
		"not used": nil,
	}
	for ownName, own := range owns {
		for groupsName, roles := range groups {
			for _, open := range []string{"", "open", "low"} {
				for _, disabled := range []bool{false, true} {
					app, u := f.app(open != ""), f.user()
					if open == "low" {
						f.must(f.q.SetAppOpen(ctx, db.SetAppOpenParams{ID: app, Open: true, DefaultRole: pgtype.Text{String: open, Valid: true}}))
					}
					f.must(f.setOwn(ctx, app, u, own))
					for _, role := range roles {
						f.must(f.setGroup(ctx, app, f.group(u), true, role))
					}
					if groupsName == "not used" {
						// They're in a group, but it gives nothing in this app.
						f.group(u)
					}
					if disabled {
						_, err := f.q.SetUserDisabled(ctx, db.SetUserDisabledParams{ID: u.ID, Disabled: true})
						f.must(err)
					}

					var allowed bool
					source := "none"
					want := []string{}
					switch {
					case disabled:
						source = "deactivated"
					case own != nil:
						source, allowed = "own", own.GetAllowed()
						if ownName == "roles" {
							want = []string{"low", "mid"}
						}
					case roles != nil:
						source, allowed = "groups", true
						switch groupsName {
						case "one":
							want = []string{"mid"}
						case "several":
							want = []string{"low", "high"}
						}
					case open != "":
						source, allowed = "everyone", true
						if open == "low" {
							want = []string{"low"}
						}
					}
					got, err := f.q.GetAccess(ctx, db.GetAccessParams{AppID: app, UserID: u.ID})
					f.must(err)
					if got.Source != source || got.Allowed != allowed || !slices.Equal(got.Roles, want) || got.Roles == nil {
						t.Errorf("own %s, groups %s, open %q, disabled %v: got %s %v %q, want %s %v %q",
							ownName, groupsName, open, disabled, got.Source, got.Allowed, got.Roles, source, allowed, want)
					}
				}
			}
		}
	}
}

func TestRemovedRoleIsKeptButNotGiven(t *testing.T) {
	f := newFixture(t)
	_, ctx := f.admin()
	app, has, hasNot := f.app(false), f.user(), f.user()
	high := &authv1.OwnAccess{Allowed: true, RoleKeys: []string{"high"}}
	f.must(f.setOwn(ctx, app, has, high))
	f.must(f.q.RemoveAppRoles(ctx, db.RemoveAppRolesParams{AppID: app, Keys: []string{"low", "mid"}}))

	got, err := f.q.GetAccess(ctx, db.GetAccessParams{AppID: app, UserID: has.ID})
	f.must(err)
	if !slices.Equal(got.Roles, []string{"high"}) {
		t.Errorf("roles = %q, want the removed one kept", got.Roles)
	}
	f.wantCode(f.setOwn(ctx, app, hasNot, high), connect.CodeFailedPrecondition)
	f.wantCode(f.setGroup(ctx, app, f.group(), true, "high"), connect.CodeFailedPrecondition)
	// Editing someone who has it doesn't mean taking it away.
	f.must(f.setOwn(ctx, app, has, &authv1.OwnAccess{Allowed: true, RoleKeys: []string{"high", "low"}}))
	f.wantCode(f.setOwn(ctx, app, has, &authv1.OwnAccess{Allowed: true, RoleKeys: []string{"made up"}}), connect.CodeInvalidArgument)
}

// The last way to lose the admin role is the one that matters, so each is
// tried on someone who has no other.
func TestNobodyRemovesTheirOwnAdminRole(t *testing.T) {
	f := newFixture(t)
	site := f.site()

	own, ctx := f.admin()
	f.wantCode(f.setOwn(ctx, site, own, nil), connect.CodeFailedPrecondition)
	f.wantCode(f.setOwn(ctx, site, own, &authv1.OwnAccess{}), connect.CodeFailedPrecondition)

	viaGroup := f.user()
	leads := f.group(viaGroup)
	f.must(f.setGroup(ctx, site, leads, true, RoleAdmin))
	ctx = auth.WithUser(t.Context(), viaGroup)
	f.wantCode(f.setGroup(ctx, site, leads, true, RoleUser), connect.CodeFailedPrecondition)
	f.wantCode(f.setGroup(ctx, site, leads, false, ""), connect.CodeFailedPrecondition)
	f.wantCode(f.setOwn(ctx, site, viaGroup, &authv1.OwnAccess{Allowed: true, RoleKeys: []string{RoleUser}}), connect.CodeFailedPrecondition)

	for _, u := range []db.User{own, viaGroup} {
		if admin, err := f.q.IsAdmin(ctx, u.ID); err != nil || !admin {
			t.Errorf("a refused change went through: %v", err)
		}
	}
	// Someone else can.
	f.must(f.setOwn(ctx, site, own, nil))
}

func TestChangesAreAuditedOnce(t *testing.T) {
	f := newFixture(t)
	_, ctx := f.admin()
	app, u := f.app(false), f.user()
	for range 2 {
		f.must(f.setOwn(ctx, app, u, &authv1.OwnAccess{Allowed: true, RoleKeys: []string{"mid", "low", "mid"}}))
	}
	var n int
	f.must(f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'user.access' AND target_id = $1
		AND details = '{"app": "Krill", "from": "no setting", "to": "low, mid"}'`, u.ID.String()).Scan(&n))
	if n != 1 {
		t.Errorf("%d audit entries, want 1", n)
	}
}

func TestExplainsAccess(t *testing.T) {
	f := newFixture(t)
	_, ctx := f.admin()
	app, u := f.app(true), f.user()
	g := f.group(u)
	f.must(f.setGroup(ctx, app, g, true, "high"))
	f.must(f.setOwn(ctx, app, u, &authv1.OwnAccess{Allowed: true, RoleKeys: []string{"low"}}))

	byUser, err := f.s.ListUserAccess(ctx, &authv1.ListUserAccessRequest{UserId: u.ID.String()})
	f.must(err)
	i := slices.IndexFunc(byUser.GetApps(), func(a *authv1.AppAccess) bool { return a.GetApp().GetId() == app.String() })
	if i < 0 || len(byUser.GetGroups()) != 1 {
		t.Fatalf("access = %v", byUser)
	}
	byApp, err := f.s.ListAppAccess(ctx, &authv1.ListAppAccessRequest{AppId: app.String()})
	f.must(err)
	j := slices.IndexFunc(byApp.GetUsers(), func(a *authv1.UserAccess) bool { return a.GetUser().GetId() == u.ID.String() })
	if j < 0 {
		t.Fatalf("access = %v", byApp)
	}
	for _, a := range []*authv1.Access{byUser.GetApps()[i].GetAccess(), byApp.GetUsers()[j].GetAccess()} {
		// What the group would give is still shown while their own setting wins.
		if a.GetSource() != authv1.AccessSource_ACCESS_SOURCE_OWN || a.GetRoles()[0].GetKey() != "low" ||
			len(a.GetGroups()) != 1 || a.GetGroups()[0].GetRoleKey() != "high" {
			t.Errorf("access = %v", a)
		}
	}
}
