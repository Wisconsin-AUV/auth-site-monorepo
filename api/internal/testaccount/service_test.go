package testaccount

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

type fixture struct {
	t    *testing.T
	pool *pgxpool.Pool
	q    *db.Queries
	c    authv1connect.TestAccountServiceClient
	app  db.App
	// request is a sign-in that app is waiting for.
	request string
	url     string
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
	f := fixture{t: t, pool: pool, q: db.New(pool)}

	name := "t" + strings.ToLower(rand.Text()[:12])
	f.app, err = f.q.CreateApp(t.Context(), db.CreateAppParams{Name: name, Url: "http://localhost:3002/"})
	f.must(err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE id IN (SELECT user_id FROM app_user_access WHERE app_id = $1)", f.app.ID)
		_ = f.q.DeleteApp(context.Background(), f.app.ID)
	})
	for i, key := range []string{"labeler", "developer", "admin"} {
		f.must(f.q.SaveAppRole(t.Context(), db.SaveAppRoleParams{
			AppID: f.app.ID, Key: key, Label: key, Permissions: []string{}, Position: int32(i),
		}))
	}
	f.request = f.newRequest(time.Hour)

	mux := http.NewServeMux()
	s := NewService(pool, Options{SignInURL: "http://localhost:5173", AccountURL: "http://id.localhost:5173"})
	s.Register(mux)
	mux.Handle(authv1connect.NewTestAccountServiceHandler(s,
		connect.WithInterceptors(auth.NewInterceptor(auth.LookupSessions(f.q), auth.Cookies{}))))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	f.c = authv1connect.NewTestAccountServiceClient(srv.Client(), srv.URL)
	return f
}

func (f fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) newRequest(ttl time.Duration) string {
	f.t.Helper()
	var id uuid.UUID
	f.must(f.pool.QueryRow(f.t.Context(), `
		INSERT INTO auth_requests (app_id, redirect_uri, response_mode, scopes, state, nonce, code_challenge, login_hint, silent, expires_at)
		VALUES ($1, '', '', '{}', '', '', '', '', false, $2) RETURNING id`, f.app.ID, time.Now().Add(ttl)).Scan(&id))
	return id.String()
}

func as(roles ...string) *authv1.OwnAccess { return &authv1.OwnAccess{Allowed: true, RoleKeys: roles} }

func (f fixture) signIn(req *authv1.SignInAsTestAccountRequest) (db.User, error) {
	f.t.Helper()
	ctx, info := connect.NewClientContext(f.t.Context())
	if _, err := f.c.SignInAsTestAccount(ctx, req); err != nil {
		return db.User{}, err
	}
	return f.signedIn(info.ResponseHeader()), nil
}

// signedIn returns who the cookie in a response belongs to.
func (f fixture) signedIn(header http.Header) db.User {
	f.t.Helper()
	res := http.Response{Header: header}
	h := http.Header{}
	for _, c := range res.Cookies() {
		h.Add("Cookie", c.Name+"="+c.Value)
	}
	s, ok, err := auth.Cookies{}.RequestSession(f.t.Context(), f.q, h)
	f.must(err)
	if !ok {
		f.t.Fatal("not signed in")
	}
	return s.User
}

func (f fixture) mustSignIn(own *authv1.OwnAccess) db.User {
	f.t.Helper()
	u, err := f.signIn(&authv1.SignInAsTestAccountRequest{RequestId: f.request, Access: own})
	f.must(err)
	return u
}

func (f fixture) wantAccess(u db.User, allowed bool, roles ...string) {
	f.t.Helper()
	got, err := f.q.GetAccess(f.t.Context(), db.GetAccessParams{AppID: f.app.ID, UserID: u.ID})
	f.must(err)
	if got.Allowed != allowed || !slices.Equal(got.Roles, roles) {
		f.t.Errorf("%s: allowed = %v with %q, want %v with %q", u.Username, got.Allowed, got.Roles, allowed, roles)
	}
}

func TestEachAccessHasItsOwnAccount(t *testing.T) {
	f := newFixture(t)
	seen := map[uuid.UUID]bool{}
	for _, tt := range []struct {
		own   *authv1.OwnAccess
		roles []string
	}{
		{as("labeler"), []string{"labeler"}},
		{as("developer"), []string{"developer"}},
		{as("admin", "labeler"), []string{"labeler", "admin"}},
		{as(), nil},
		{&authv1.OwnAccess{}, nil},
	} {
		u := f.mustSignIn(tt.own)
		f.wantAccess(u, tt.own.GetAllowed(), tt.roles...)
		if seen[u.ID] {
			t.Errorf("%s has two kinds of access", u.Username)
		}
		seen[u.ID] = true
		if !u.EmailVerifiedAt.Valid {
			t.Errorf("%s has to verify an email nobody can read", u.Username)
		}
		if again := f.mustSignIn(tt.own); again.ID != u.ID {
			t.Errorf("%s became %s the second time", u.Username, again.Username)
		}
	}
	if a, b := f.mustSignIn(as("admin", "labeler")), f.mustSignIn(as("labeler", "admin", "admin")); a.ID != b.ID {
		t.Error("the order of roles matters")
	}
}

func TestNewPerson(t *testing.T) {
	f := newFixture(t)
	usual := f.mustSignIn(as("labeler"))
	fresh, err := f.signIn(&authv1.SignInAsTestAccountRequest{RequestId: f.request, Access: as("labeler"), NewPerson: true})
	f.must(err)
	if fresh.ID == usual.ID {
		t.Error("signed in the same person")
	}
	f.wantAccess(fresh, true, "labeler")
	if f.mustSignIn(as("labeler")).ID != usual.ID {
		t.Error("the new person replaced the usual one")
	}
}

func TestAccessIsPutBack(t *testing.T) {
	f := newFixture(t)
	u := f.mustSignIn(as("labeler"))
	_, err := access.SetOwn(t.Context(), f.q, f.app, u, &access.Own{Allowed: true, Roles: []string{"admin"}})
	f.must(err)
	f.mustSignIn(as("labeler"))
	f.wantAccess(u, true, "labeler")
}

// A real account must never be signed in without its password, even one that
// has the name a test account would get.
func TestRealAccountsAreLeftAlone(t *testing.T) {
	f := newFixture(t)
	name := playerUsername(players[0])
	real, err := f.q.CreateUser(t.Context(), db.CreateUserParams{Name: players[0], Username: name, Email: name + "@" + emailDomain})
	f.must(err)
	t.Cleanup(func() { _, _ = f.q.DeleteUser(context.Background(), real.ID) })
	if u := f.mustSignIn(as("labeler")); u.ID == real.ID {
		t.Error("signed in to a real account")
	}
	if r := f.open("role=labeler&as=" + name); r.status != http.StatusForbidden {
		t.Errorf("asking for a real account: %d %s", r.status, r.body)
	}
	f.wantAccess(real, false)
}

func TestRefused(t *testing.T) {
	f := newFixture(t)
	_, err := f.pool.Exec(t.Context(), "UPDATE app_roles SET removed_at = now() WHERE app_id = $1 AND key = 'developer'", f.app.ID)
	f.must(err)
	u := f.mustSignIn(as("admin"))
	_, err = f.q.SetUserDisabled(t.Context(), db.SetUserDisabledParams{ID: u.ID, Disabled: true})
	f.must(err)

	count := func() (n int) {
		f.must(f.pool.QueryRow(t.Context(), "SELECT count(*) FROM users WHERE email LIKE '%@' || $1::text", emailDomain).Scan(&n))
		return n
	}
	before := count()
	for name, tt := range map[string]struct {
		req  *authv1.SignInAsTestAccountRequest
		want connect.Code
	}{
		"unknown role":    {&authv1.SignInAsTestAccountRequest{RequestId: f.request, Access: as("owner")}, connect.CodeInvalidArgument},
		"removed role":    {&authv1.SignInAsTestAccountRequest{RequestId: f.request, Access: as("developer")}, connect.CodeInvalidArgument},
		"deactivated":     {&authv1.SignInAsTestAccountRequest{RequestId: f.request, Access: as("admin")}, connect.CodePermissionDenied},
		"expired sign-in": {&authv1.SignInAsTestAccountRequest{RequestId: f.newRequest(-time.Minute), Access: as("labeler")}, connect.CodeNotFound},
		"bad request ID":  {&authv1.SignInAsTestAccountRequest{RequestId: "1", Access: as("labeler")}, connect.CodeInvalidArgument},
	} {
		if _, err := f.signIn(tt.req); connect.CodeOf(err) != tt.want {
			t.Errorf("%s: err = %v, want %v", name, err, tt.want)
		}
	}

	if after := count(); after != before {
		t.Errorf("refused sign-ins left %d accounts behind", after-before)
	}
}

func TestListTestRoles(t *testing.T) {
	f := newFixture(t)
	_, err := f.pool.Exec(t.Context(), "UPDATE app_roles SET removed_at = now() WHERE app_id = $1 AND key = 'admin'", f.app.ID)
	f.must(err)
	keys := func(id string) (string, []string) {
		res, err := f.c.ListTestRoles(t.Context(), &authv1.ListTestRolesRequest{RequestId: id})
		f.must(err)
		var out []string
		for _, r := range res.GetRoles() {
			out = append(out, r.GetKey())
		}
		return res.GetApp().GetId(), out
	}
	if id, got := keys(f.request); id != f.app.ID.String() || !slices.Equal(got, []string{"labeler", "developer"}) {
		t.Errorf("app %s has %q", id, got)
	}
	if _, got := keys(""); !slices.Equal(got, []string{access.RoleUser, access.RoleAdmin}) {
		t.Errorf("this site has %q", got)
	}
}
