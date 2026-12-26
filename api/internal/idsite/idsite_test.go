package idsite

import (
	"bytes"
	"context"
	"crypto/rand"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/openid"
)

const (
	signInURL  = "https://auth.example.com"
	accountURL = "https://id.example.com"
	password   = "Correct-Horse-9"
)

// browser talks to both sites without a network, keeping cookies like a
// browser would: per host, and refusing __Host- ones that break the rules.
type browser struct {
	t       *testing.T
	sites   http.Handler
	cookies map[string]map[string]string
}

func (b *browser) RoundTrip(r *http.Request) (*http.Response, error) {
	jar := b.cookies[r.URL.Host]
	for name, value := range jar {
		r.AddCookie(&http.Cookie{Name: name, Value: value}) //nolint:gosec // on a request
	}
	r.Host = r.URL.Host
	if r.Body == nil {
		r.Body = http.NoBody
	}
	w := httptest.NewRecorder()
	b.sites.ServeHTTP(w, r)
	res := w.Result()
	for _, c := range res.Cookies() {
		if strings.HasPrefix(c.Name, "__Host-") && (!c.Secure || c.Path != "/" || c.Domain != "") {
			b.t.Errorf("a browser would refuse %s", c)
			continue
		}
		if jar == nil {
			jar = map[string]string{}
			b.cookies[r.URL.Host] = jar
		}
		if c.MaxAge < 0 || c.Value == "" {
			delete(jar, c.Name)
		} else {
			jar[c.Name] = c.Value
		}
	}
	return res, nil
}

// open follows redirects to the first page of the web app.
func (b *browser) open(to string) string {
	b.t.Helper()
	for range 10 {
		r, err := http.NewRequestWithContext(b.t.Context(), http.MethodGet, to, nil)
		if err != nil {
			b.t.Fatal(err)
		}
		res, err := b.RoundTrip(r)
		if err != nil {
			b.t.Fatal(err)
		}
		_ = res.Body.Close()
		loc := res.Header.Get("Location")
		if loc == "" {
			return to
		}
		next, err := r.URL.Parse(loc)
		if err != nil {
			b.t.Fatal(err)
		}
		to = next.String()
	}
	b.t.Fatalf("went around in circles at %s", to)
	return ""
}

func (b *browser) auth(site string) authv1connect.AuthServiceClient {
	return authv1connect.NewAuthServiceClient(&http.Client{Transport: b}, site)
}

func (b *browser) user(site string) *authv1.User {
	b.t.Helper()
	res, err := b.auth(site).GetSession(b.t.Context(), &authv1.GetSessionRequest{})
	if err != nil {
		b.t.Fatal(err)
	}
	return res.GetUser()
}

type fixture struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	sites http.Handler
	user  db.User
}

func (f fixture) browser(t *testing.T) *browser {
	return &browser{t: t, sites: f.sites, cookies: map[string]map[string]string{}}
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	f := fixture{pool: pool, q: db.New(pool)}
	cookies := auth.Cookies{Secure: true}
	signIn, account := http.NewServeMux(), http.NewServeMux()
	provider, err := openid.New(ctx, pool, openid.Options{
		Issuer: signInURL, EncryptionKey: bytes.Repeat([]byte{7}, 32), Cookies: cookies,
		RequireVerifiedEmail: func() bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	provider.Register(signIn)
	h, err := New(ctx, pool, Options{SignInURL: signInURL, AccountURL: accountURL, Cookies: cookies, SignIn: signIn})
	if err != nil {
		t.Fatal(err)
	}
	h.Register(account)
	opts := connect.WithInterceptors(auth.NewInterceptor(auth.LookupSessions(f.q), cookies))
	page := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for _, mux := range []*http.ServeMux{signIn, account} {
		mux.Handle(authv1connect.NewAuthServiceHandler(auth.NewService(pool, func() auth.Options { return auth.Options{Cookies: cookies} }), opts))
		mux.Handle(authv1connect.NewAppServiceHandler(app.NewService(pool, signInURL), opts))
		mux.Handle("/", page)
	}
	if f.sites, err = auth.Sites(signInURL, accountURL, signIn, account, page); err != nil {
		t.Fatal(err)
	}

	name := "t" + strings.ToLower(rand.Text()[:16])
	if f.user, err = f.q.CreateUser(ctx, db.CreateUserParams{Name: "Cooper", Username: name, Email: name + "@wisc.edu"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.q.DeleteUser(context.Background(), f.user.ID) })
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.q.SetPassword(ctx, db.SetPasswordParams{UserID: f.user.ID, Hash: hash}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fixture) signIn(b *browser, next string) {
	b.t.Helper()
	login := b.open(accountURL + "/sign-in?next=" + url.QueryEscape(next))
	u, err := url.Parse(login)
	if err != nil {
		b.t.Fatal(err)
	}
	if u.Host != "auth.example.com" || u.Path != "/login" {
		b.t.Fatalf("sent to %s, want the sign-in page", login)
	}
	if _, err := b.auth(signInURL).Login(b.t.Context(), &authv1.LoginRequest{Login: f.user.Email, Password: password}); err != nil {
		b.t.Fatal(err)
	}
	if at := b.open(signInURL + u.Query().Get("next")); at != accountURL+next {
		b.t.Fatalf("ended up at %s, want %s", at, accountURL+next)
	}
}

func TestSignInAndOut(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	if b.user(accountURL) != nil {
		t.Fatal("signed in already")
	}
	f.signIn(b, "/account?tab=sessions")
	if got := b.user(accountURL); got.GetId() != f.user.ID.String() {
		t.Fatalf("signed in as %v", got)
	}

	// The two cookies aren't interchangeable.
	ssoToken, idToken := b.cookies["auth.example.com"]["__Host-auth_session"], b.cookies["id.example.com"]["__Host-id_session"]
	thief := f.browser(t)
	thief.cookies["id.example.com"] = map[string]string{"__Host-id_session": ssoToken, "__Host-auth_session": ssoToken}
	thief.cookies["auth.example.com"] = map[string]string{"__Host-auth_session": idToken, "__Host-id_session": idToken}
	if thief.user(accountURL) != nil || thief.user(signInURL) != nil {
		t.Error("one site's cookie works on the other")
	}

	if _, err := b.auth(accountURL).Logout(t.Context(), &authv1.LogoutRequest{}); err != nil {
		t.Fatal(err)
	}
	if b.user(accountURL) != nil || b.user(signInURL) != nil {
		t.Error("still signed in after signing out")
	}
}

func TestAdminRoleOnlyWorksOnTheAccountSite(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	f.signIn(b, "/")
	list := func(site string) error {
		_, err := authv1connect.NewAppServiceClient(&http.Client{Transport: b}, site).ListApps(t.Context(), &authv1.ListAppsRequest{})
		return err
	}
	if err := list(accountURL); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("as a user: err = %v", err)
	}
	// Works without signing in again.
	if _, err := access.SetSiteRole(t.Context(), f.q, f.user, access.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := list(accountURL); err != nil {
		t.Errorf("as an admin: %v", err)
	}
	if err := list(signInURL); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("on the sign-in site: err = %v", err)
	}
}

func (f fixture) ageSessions(t *testing.T) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), `
		WITH aged AS (
			UPDATE sessions SET signed_in_at = signed_in_at - interval '1 hour' WHERE user_id = $1 RETURNING id, signed_in_at
		)
		UPDATE id_sessions i SET signed_in_at = aged.signed_in_at FROM aged WHERE i.session_id = aged.id`, f.user.ID); err != nil {
		t.Fatal(err)
	}
}

// changeEmail makes a change that needs a recent sign-in.
func (b *browser) changeEmail(u db.User, email string) error {
	_, err := b.auth(accountURL).UpdateProfile(b.t.Context(), &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: email})
	return err
}

func TestConfirmingOnlyCountsInThatBrowser(t *testing.T) {
	f := newFixture(t)
	laptop, phone := f.browser(t), f.browser(t)
	f.signIn(laptop, "/")
	f.signIn(phone, "/")
	if err := laptop.changeEmail(f.user, "1-"+f.user.Email); err != nil {
		t.Errorf("just signed in: %v", err)
	}
	f.ageSessions(t)
	for _, b := range []*browser{laptop, phone} {
		if err := b.changeEmail(f.user, "2-"+f.user.Email); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("err = %v", err)
		}
	}

	confirm := func(site, password string) error {
		_, err := laptop.auth(site).ConfirmPassword(t.Context(), &authv1.ConfirmPasswordRequest{Password: password})
		return err
	}
	if err := confirm(signInURL, password); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("on the sign-in site: err = %v", err)
	}
	if err := confirm(accountURL, "Wrong-Horse-9"); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("wrong password: err = %v", err)
	}
	if err := laptop.changeEmail(f.user, "2-"+f.user.Email); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("after a wrong password: err = %v", err)
	}
	copied := laptop.thief()
	if err := confirm(accountURL, password); err != nil {
		t.Fatal(err)
	}
	if err := laptop.changeEmail(f.user, "2-"+f.user.Email); err != nil {
		t.Errorf("after confirming: %v", err)
	}
	if copied.user(accountURL) != nil {
		t.Error("a copy of the cookie from before is confirmed too")
	}
	if err := phone.changeEmail(f.user, "3-"+f.user.Email); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("in the other browser: err = %v", err)
	}

	if _, err := f.pool.Exec(t.Context(), `
		UPDATE id_sessions SET confirmed_at = now() - interval '11 minutes'
		FROM sessions s WHERE s.id = session_id AND s.user_id = $1`, f.user.ID); err != nil {
		t.Fatal(err)
	}
	if err := laptop.changeEmail(f.user, "3-"+f.user.Email); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("11 minutes later: err = %v", err)
	}
}

func TestSigningInAgainConfirms(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	f.signIn(b, "/")
	f.ageSessions(t)

	// Without again, someone signed in goes straight through and proves nothing.
	if at := b.open(accountURL + "/sign-in?next=/account"); at != accountURL+"/account" {
		t.Fatalf("sent to %s", at)
	}
	if err := b.changeEmail(f.user, "new-"+f.user.Email); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("err = %v", err)
	}

	login, err := url.Parse(b.open(accountURL + "/sign-in?again=1&next=/account"))
	if err != nil {
		t.Fatal(err)
	}
	if login.Path != "/login" || login.Query().Get("again") != "1" {
		t.Fatalf("sent to %s, want the sign-in page", login)
	}
	if _, err := b.auth(signInURL).Login(t.Context(), &authv1.LoginRequest{Login: f.user.Email, Password: password}); err != nil {
		t.Fatal(err)
	}
	if at := b.open(signInURL + login.Query().Get("next")); at != accountURL+"/account" {
		t.Fatalf("ended up at %s", at)
	}
	if err := b.changeEmail(f.user, "new-"+f.user.Email); err != nil {
		t.Error(err)
	}
}

// callbackFrom follows redirects from to until the one that finishes signing in
// to the account site, and returns it without opening it.
func (b *browser) callbackFrom(to string) string {
	b.t.Helper()
	for range 5 {
		r, err := http.NewRequestWithContext(b.t.Context(), http.MethodGet, to, nil)
		if err != nil {
			b.t.Fatal(err)
		}
		if r.URL.Path == callbackPath {
			return to
		}
		res, err := b.RoundTrip(r)
		if err != nil {
			b.t.Fatal(err)
		}
		_ = res.Body.Close()
		next, err := r.URL.Parse(res.Header.Get("Location"))
		if err != nil {
			b.t.Fatal(err)
		}
		to = next.String()
	}
	b.t.Fatalf("never got to the callback from %s", to)
	return ""
}

// thief is a browser with a copy of every cookie b has.
func (b *browser) thief() *browser {
	out := &browser{t: b.t, sites: b.sites, cookies: map[string]map[string]string{}}
	for host, jar := range b.cookies {
		out.cookies[host] = maps.Clone(jar)
	}
	return out
}

func TestChangingThePasswordEndsCopiedSessions(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	f.signIn(b, "/")
	copied, own := b.thief(), b.thief()
	// This one has a session on the account site apart from the owner's.
	delete(own.cookies, "id.example.com")
	if at := own.open(accountURL + "/sign-in"); at != accountURL+"/" || own.user(accountURL) == nil {
		t.Fatalf("sent to %s", at)
	}

	if _, err := b.auth(accountURL).ChangePassword(t.Context(), &authv1.ChangePasswordRequest{
		CurrentPassword: password, NewPassword: "Another-Horse-9",
	}); err != nil {
		t.Fatal(err)
	}
	for name, thief := range map[string]*browser{"same session": copied, "its own": own} {
		if thief.user(accountURL) != nil || thief.user(signInURL) != nil {
			t.Errorf("%s: still signed in", name)
		}
	}
	if b.user(accountURL) == nil {
		t.Error("whoever changed the password was signed out")
	}
	if err := b.changeEmail(f.user, "new-"+f.user.Email); err != nil {
		t.Errorf("after typing the password: %v", err)
	}
}

func TestSigningInAgainEndsCopiedAccountSessions(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	f.signIn(b, "/")
	copied, own, late := b.thief(), b.thief(), b.thief()
	delete(own.cookies, "id.example.com")
	own.open(accountURL + "/sign-in")
	f.ageSessions(t)
	held := late.callbackFrom(accountURL + "/sign-in")

	if _, err := b.auth(signInURL).Login(t.Context(), &authv1.LoginRequest{Login: f.user.Email, Password: password}); err != nil {
		t.Fatal(err)
	}
	for name, thief := range map[string]*browser{"same session": copied, "its own": own, "a code from before": late} {
		if thief == late {
			late.open(held)
		}
		if thief.user(accountURL) != nil {
			t.Errorf("%s: still signed in", name)
		}
	}
	if b.open(accountURL + "/sign-in"); b.user(accountURL) == nil {
		t.Error("whoever signed in can't get back to their account")
	}
}

func TestLosingAccessToTheAccountSite(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	f.signIn(b, "/")
	_, err := f.pool.Exec(t.Context(), `INSERT INTO app_user_access (app_id, user_id, allowed) SELECT id, $1, false FROM apps WHERE internal`, f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.user(accountURL) != nil {
		t.Error("still signed in")
	}
	if at := b.open(accountURL + "/sign-in"); !strings.HasPrefix(at, signInURL+"/no-access?") {
		t.Errorf("sent to %s", at)
	}
}

func TestCallbackNeedsItsOwnSignIn(t *testing.T) {
	f := newFixture(t)
	victim, attacker := f.browser(t), f.browser(t)
	// Signing someone in to an account that isn't theirs would have them save
	// their own things in it.
	f.signIn(attacker, "/")
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, accountURL+"/sign-in", nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		res, err := attacker.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		next, err := r.URL.Parse(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if r, err = http.NewRequestWithContext(t.Context(), http.MethodGet, next.String(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if r.URL.Path != callbackPath || r.URL.Query().Get("code") == "" {
		t.Fatalf("attacker is at %s", r.URL)
	}
	if at := victim.open(r.URL.String()); at != accountURL+failedPage {
		t.Errorf("sent to %s", at)
	}
	if victim.user(accountURL) != nil {
		t.Error("signed in to someone else's account")
	}
}

func TestLocalPath(t *testing.T) {
	for next, want := range map[string]string{
		"/admin/users?q=a":              "/admin/users?q=a",
		"":                              "/",
		"admin":                         "/",
		"//evil.example":                "/",
		`/\evil.example`:                "/",
		"https://evil.example":          "/",
		"javascript:alert(1)":           "/",
		"/\t/evil.example":              "/",
		"/" + strings.Repeat("a", 2000): "/",
	} {
		if got := localPath(next); got != want {
			t.Errorf("localPath(%q) = %q, want %q", next, got, want)
		}
	}
}

func TestAccountSignInsDontPileUp(t *testing.T) {
	f := newFixture(t)
	b := f.browser(t)
	f.signIn(b, "/")
	for range 15 {
		again := b.thief()
		delete(again.cookies, "id.example.com")
		again.open(accountURL + "/sign-in")
		if again.user(accountURL) == nil {
			t.Fatal("the newest one doesn't work")
		}
	}
	var n int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM id_sessions i JOIN sessions s ON s.id = i.session_id WHERE s.user_id = $1`, f.user.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 10 {
		t.Errorf("%d account sessions, want 10", n)
	}
}
