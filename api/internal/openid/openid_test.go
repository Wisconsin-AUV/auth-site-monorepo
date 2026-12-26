package openid

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/op"
	"golang.org/x/oauth2"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	callback  = "http://localhost:9/callback"
	signedOut = "http://localhost:9/bye"
)

var testKey = bytes.Repeat([]byte{7}, 32)

func testPool(t *testing.T) *pgxpool.Pool { return poolIn(t, "public") }

// newSchema is for tests that act on whole tables, which would get in the way
// of the packages being tested at the same time.
func newSchema(t *testing.T) string {
	t.Helper()
	pool := testPool(t)
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := pool.Exec(t.Context(), "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DROP SCHEMA "+name+" CASCADE") })
	return name
}

func poolIn(t *testing.T, schema string) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

// server is the provider behind a real HTTP server, with one person who can
// sign in.
type server struct {
	t    *testing.T
	mux  *http.ServeMux
	url  string
	pool *pgxpool.Pool
	q    *db.Queries
	user db.User
	p    *Provider
	// stop cuts the provider off from the database, but not the test.
	stop func()
}

func newServer(t *testing.T) *server { return newServerIn(t, "public") }

func newServerIn(t *testing.T, schema string) *server {
	t.Helper()
	pool := poolIn(t, schema)
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	own := poolIn(t, schema)
	p, err := New(t.Context(), own, Options{
		Issuer:               srv.URL,
		EncryptionKey:        testKey,
		RequireVerifiedEmail: func() bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	p.Register(mux)
	s := &server{t: t, mux: mux, url: srv.URL, pool: pool, q: db.New(pool), p: p, stop: own.Close}
	s.user = s.newUser()
	return s
}

func (s *server) newUser() db.User {
	s.t.Helper()
	name := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	u, err := s.q.CreateUser(s.t.Context(), db.CreateUserParams{Name: "Cooper Flagg", Username: name, Email: name + "@wisc.edu"})
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _, _ = s.q.DeleteUser(context.Background(), u.ID) })
	if u, err = s.q.MarkEmailVerified(s.t.Context(), db.MarkEmailVerifiedParams{ID: u.ID, Email: u.Email}); err != nil {
		s.t.Fatal(err)
	}
	return u
}

func (s *server) exec(sql string, args ...any) {
	s.t.Helper()
	tag, err := s.pool.Exec(s.t.Context(), sql, args...)
	if err != nil {
		s.t.Fatal(err)
	}
	if tag.RowsAffected() == 0 {
		s.t.Fatalf("changed nothing: %s", sql)
	}
}

// testApp is a connected app, using a client library that isn't the one the
// provider is built on.
type testApp struct {
	*server
	oauth2.Config
	provider *oidc.Provider
}

func (s *server) newApp(pkce bool) testApp {
	s.t.Helper()
	return s.connect(app.Settings{
		Name: "Krill", SignInURIs: []string{callback}, SignOutURIs: []string{signedOut}, RequirePKCE: pkce,
	})
}

func (s *server) connect(settings app.Settings) testApp {
	s.t.Helper()
	row, secret, err := app.Create(s.t.Context(), s.pool, settings, true)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM apps WHERE id = $1`, row.ID)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM audit_log WHERE target_id = $1`, row.ID.String())
	})
	provider, err := oidc.NewProvider(s.t.Context(), s.url)
	if err != nil {
		s.t.Fatal(err)
	}
	endpoint := provider.Endpoint()
	// Left to work this out, the client retries errors and hides them.
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	return testApp{server: s, provider: provider, Config: oauth2.Config{
		ClientID:     row.ID.String(),
		ClientSecret: secret,
		Endpoint:     endpoint,
		RedirectURL:  callback,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", oidc.ScopeOfflineAccess},
	}}
}

type browser struct {
	*server
	client *http.Client
}

func (s *server) newBrowser() browser {
	s.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		s.t.Fatal(err)
	}
	return browser{server: s, client: &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// signIn is what the sign-in page's RPC does.
func (b browser) signIn(u db.User) {
	b.t.Helper()
	ctx := b.t.Context()
	base := b.at(b.url)
	h := http.Header{}
	for _, c := range b.client.Jar.Cookies(base) {
		h.Add("Cookie", c.String())
	}
	old, ok, err := (auth.Cookies{}).RequestSession(ctx, b.q, h)
	if err != nil {
		b.t.Fatal(err)
	}
	if ok {
		ctx = auth.WithSession(ctx, old)
	}
	cookie, err := auth.Cookies{}.StartSession(ctx, b.q, u.ID, auth.MethodPassword)
	if err != nil {
		b.t.Fatal(err)
	}
	b.client.Jar.SetCookies(base, []*http.Cookie{cookie})
}

func (s *server) at(raw string) *url.URL {
	s.t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		s.t.Fatal(err)
	}
	return u
}

func (b browser) get(to string) (status int, header http.Header, body string) {
	b.t.Helper()
	req, err := http.NewRequestWithContext(b.t.Context(), http.MethodGet, to, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	res, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return res.StatusCode, res.Header, string(raw)
}

// open follows redirects through the provider's endpoints, and returns the
// first address outside them: a page of the web app, or the app.
func (b browser) open(to string) *url.URL {
	b.t.Helper()
	for range 5 {
		status, header, _ := b.get(to)
		if header.Get("Location") == "" {
			b.t.Fatalf("%s answered %d without a redirect", to, status)
		}
		next := b.at(to).ResolveReference(b.at(header.Get("Location")))
		if !strings.HasPrefix(next.Path, "/authorize") {
			return next
		}
		to = next.String()
	}
	b.t.Fatalf("too many redirects at %s", to)
	return nil
}

const verifier = "a-verifier-that-is-long-enough-to-be-allowed-by-the-spec"

func (a testApp) authURL(opts ...oauth2.AuthCodeOption) string {
	return a.AuthCodeURL("state-1", append([]oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier), oidc.Nonce("nonce-1")}, opts...)...)
}

func (a testApp) code(b browser, opts ...oauth2.AuthCodeOption) string {
	a.t.Helper()
	back := b.open(a.authURL(opts...))
	code := back.Query().Get("code")
	if code == "" || !strings.HasPrefix(back.String(), callback+"?") {
		a.t.Fatalf("no code: sent to %s", back)
	}
	return code
}

func (a testApp) exchange(code string) (*oauth2.Token, error) {
	return a.Exchange(a.t.Context(), code, oauth2.VerifierOption(verifier))
}

// tokens signs in to the app in a new browser.
func (a testApp) tokens() *oauth2.Token {
	a.t.Helper()
	b := a.newBrowser()
	b.signIn(a.user)
	tok, err := a.exchange(a.code(b))
	if err != nil {
		a.t.Fatal(err)
	}
	return tok
}

func (a testApp) refresh(token string) (*oauth2.Token, error) {
	return a.TokenSource(a.t.Context(), &oauth2.Token{RefreshToken: token}).Token()
}

func (a testApp) mustRefresh(token string) *oauth2.Token {
	a.t.Helper()
	tok, err := a.refresh(token)
	if err != nil {
		a.t.Fatal(err)
	}
	return tok
}

func (a testApp) userInfo(tok *oauth2.Token) (*oidc.UserInfo, error) {
	return a.provider.UserInfo(a.t.Context(), oauth2.StaticTokenSource(tok))
}

// wantWorking and wantEnded check every token from a sign-in. wantWorking
// leaves the refresh token alone, since using it would replace it.
func (a testApp) wantWorking(tok *oauth2.Token) {
	a.t.Helper()
	if _, err := a.userInfo(tok); err != nil {
		a.t.Errorf("access token stopped working: %v", err)
	}
}

func (a testApp) wantEnded(tok *oauth2.Token) {
	a.t.Helper()
	if _, err := a.userInfo(tok); err == nil {
		a.t.Error("access token still works")
	}
	_, err := a.refresh(tok.RefreshToken)
	a.wantRefused(err, "invalid_grant")
}

func (a testApp) wantRefused(err error, code string) {
	a.t.Helper()
	var re *oauth2.RetrieveError
	if !errors.As(err, &re) || re.ErrorCode != code {
		a.t.Errorf("err = %v, want %s", err, code)
	}
}

func (a testApp) idToken(tok *oauth2.Token) (*oidc.IDToken, string) {
	a.t.Helper()
	raw, _ := tok.Extra("id_token").(string)
	id, err := a.provider.Verifier(&oidc.Config{ClientID: a.ClientID}).Verify(a.t.Context(), raw)
	if err != nil {
		a.t.Fatal(err)
	}
	return id, raw
}

func TestSignInRefreshAndSignOut(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()

	// Signed out, they get the sign-in page, which returns to the request.
	login := b.open(a.authURL(oauth2.SetAuthURLParam("login_hint", "cooper@wisc.edu")))
	if login.Path != loginPage || login.Query().Get("login") != "cooper@wisc.edu" || login.Query().Has("again") {
		t.Fatalf("sent to %s", login)
	}
	b.signIn(s.user)
	back := b.open(s.url + login.Query().Get("next")).Query()
	if back.Get("state") != "state-1" || back.Get("iss") != s.url {
		t.Errorf("returned %v", back)
	}
	tok, err := a.exchange(back.Get("code"))
	if err != nil {
		t.Fatal(err)
	}

	id, raw := a.idToken(tok)
	var claims struct {
		SID      string   `json:"sid"`
		AMR      []string `json:"amr"`
		AuthTime int64    `json:"auth_time"`
		Email    string   `json:"email"`
	}
	if err := id.Claims(&claims); err != nil {
		t.Fatal(err)
	}
	if id.Subject != s.user.ID.String() || id.Nonce != "nonce-1" || claims.SID == "" || claims.AuthTime == 0 ||
		fmt.Sprint(claims.AMR) != "[pwd]" || claims.Email != "" {
		t.Errorf("id token = %+v, claims = %+v", id, claims)
	}
	if err := id.VerifyAccessToken(tok.AccessToken); err != nil {
		t.Error(err)
	}
	info, err := a.userInfo(tok)
	if err != nil {
		t.Fatal(err)
	}
	var profile struct {
		Name     string `json:"name"`
		Username string `json:"preferred_username"`
	}
	if err := info.Claims(&profile); err != nil {
		t.Fatal(err)
	}
	if info.Email != s.user.Email || !info.EmailVerified || profile.Name != s.user.Name || profile.Username != s.user.Username {
		t.Errorf("userinfo = %+v, %+v", info, profile)
	}

	// Already signed in, they go straight back.
	a.code(b)

	next := a.mustRefresh(tok.RefreshToken)
	if next.RefreshToken == tok.RefreshToken {
		t.Error("refresh token wasn't replaced")
	}
	a.wantWorking(next)

	to := b.open(s.url + "/end_session?" + url.Values{
		"id_token_hint": {raw}, "post_logout_redirect_uri": {signedOut}, "state": {"s2"},
	}.Encode())
	if to.String() != signedOut+"?state=s2" {
		t.Errorf("sent to %s after signing out", to)
	}
	if cookies := b.client.Jar.Cookies(s.at(s.url)); len(cookies) != 0 {
		t.Errorf("cookies left: %v", cookies)
	}
	a.wantEnded(next)
	if to := b.open(a.authURL()); to.Path != loginPage {
		t.Errorf("still signed in: sent to %s", to)
	}
}

func TestCodeUsedTwiceEndsTheSignIn(t *testing.T) {
	a := newServer(t).newApp(true)
	b := a.newBrowser()
	b.signIn(a.user)
	code := a.code(b)
	tok, err := a.exchange(code)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.exchange(code)
	a.wantRefused(err, "invalid_grant")
	a.wantEnded(tok)
}

// A code can be seen in a browser's history, so knowing one mustn't be enough
// to use it up or end the sign-in.
func TestCodeNeedsItsApp(t *testing.T) {
	s := newServer(t)
	a, other := s.newApp(true), s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)
	stranger := a
	stranger.ClientSecret = "wrong"

	code := a.code(b)
	try := func() {
		t.Helper()
		_, err := stranger.exchange(code)
		a.wantRefused(err, "invalid_client")
		_, err = other.exchange(code)
		a.wantRefused(err, "invalid_grant")
	}
	try()
	tok, err := a.exchange(code)
	if err != nil {
		t.Fatal(err)
	}
	try()
	a.wantWorking(tok)
}

func TestCodeNeedsItsVerifierAndExpires(t *testing.T) {
	a := newServer(t).newApp(true)
	b := a.newBrowser()
	b.signIn(a.user)

	_, err := a.Exchange(t.Context(), a.code(b))
	a.wantRefused(err, "invalid_request")
	_, err = a.Exchange(t.Context(), a.code(b), oauth2.VerifierOption(strings.Repeat("x", 50)))
	a.wantRefused(err, "invalid_grant")

	code := a.code(b)
	a.exec(`UPDATE auth_requests SET code_expires_at = now() WHERE code_hash = $1`, hashToken(code))
	_, err = a.exchange(code)
	a.wantRefused(err, "invalid_grant")
}

func TestStolenRefreshTokenEndsTheSignIn(t *testing.T) {
	a := newServer(t).newApp(true)
	afterGrace := func(token string) {
		a.exec(`UPDATE refresh_tokens SET replaced_at = replaced_at - interval '1 minute' WHERE token_hash = $1`, hashToken(token))
	}

	t.Run("used after the grace period", func(t *testing.T) {
		first := a.tokens()
		second := a.mustRefresh(first.RefreshToken)
		afterGrace(first.RefreshToken)
		_, err := a.refresh(first.RefreshToken)
		a.wantRefused(err, "invalid_grant")
		a.wantEnded(second)
	})
	t.Run("used once its replacement was", func(t *testing.T) {
		first := a.tokens()
		second := a.mustRefresh(first.RefreshToken)
		third := a.mustRefresh(second.RefreshToken)
		_, err := a.refresh(first.RefreshToken)
		a.wantRefused(err, "invalid_grant")
		a.wantEnded(third)
	})
	t.Run("retried by both the app and a thief", func(t *testing.T) {
		first := a.tokens()
		lost := a.mustRefresh(first.RefreshToken)
		retry := a.mustRefresh(first.RefreshToken)
		a.wantWorking(retry)
		_, err := a.refresh(lost.RefreshToken)
		a.wantRefused(err, "invalid_grant")
		a.wantEnded(retry)
	})
}

func TestReuseDuringARefreshStillEndsTheSignIn(t *testing.T) {
	a := newServer(t).newApp(true)
	for range 20 {
		first := a.tokens()
		second := a.mustRefresh(first.RefreshToken)
		a.exec(`UPDATE refresh_tokens SET replaced_at = replaced_at - interval '1 minute' WHERE token_hash = $1`, hashToken(first.RefreshToken))
		done := make(chan *oauth2.Token)
		go func() {
			tok, _ := a.refresh(second.RefreshToken)
			done <- tok
		}()
		_, err := a.refresh(first.RefreshToken)
		a.wantRefused(err, "invalid_grant")
		if third := <-done; third != nil {
			a.wantEnded(third)
		}
	}
}

func TestSessionsEndDuringARefresh(t *testing.T) {
	a := newServer(t).newApp(true)
	for range 20 {
		tok := a.tokens()
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = a.refresh(tok.RefreshToken)
		}()
		if _, err := a.q.EndUserSessions(t.Context(), a.user.ID); err != nil {
			t.Error(err)
		}
		<-done
	}
}

func TestDatabaseFaultIsNotARefusal(t *testing.T) {
	a := newServer(t).newApp(true)
	tok := a.tokens()
	b := a.newBrowser()
	b.signIn(a.user)
	code := a.code(b)
	a.stop()
	_, err := a.refresh(tok.RefreshToken)
	a.wantRefused(err, "server_error")
	_, err = a.exchange(code)
	a.wantRefused(err, "server_error")
}

func TestNarrowerRefreshCanStillSignOut(t *testing.T) {
	a := newServer(t).newApp(true)
	first := a.tokens()
	tok, err := a.Exchange(t.Context(), "", oauth2.SetAuthURLParam("grant_type", "refresh_token"),
		oauth2.SetAuthURLParam("refresh_token", first.RefreshToken), oauth2.SetAuthURLParam("scope", "email"))
	if err != nil {
		t.Fatal(err)
	}
	_, raw := a.idToken(tok)
	if to := a.newBrowser().open(a.url + "/end_session?id_token_hint=" + raw); to.Path != signedOutPage {
		t.Errorf("sent to %s", to)
	}
	a.wantEnded(tok)
}

func TestRefreshCanBeRetried(t *testing.T) {
	a := newServer(t).newApp(true)
	first := a.tokens()
	a.mustRefresh(first.RefreshToken)
	a.mustRefresh(first.RefreshToken)
	a.wantWorking(a.mustRefresh(a.mustRefresh(first.RefreshToken).RefreshToken))
}

func TestBadRequestsNeverReachAnUnknownAddress(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)

	for _, uri := range []string{
		"https://evil.example/callback", callback + "/", callback + "?x=1", "http://localhost:9/callback/../other",
		"http://localhost:10/callback", "HTTP://localhost:9/callback", signedOut,
	} {
		if to := b.open(a.authURL(oauth2.SetAuthURLParam("redirect_uri", uri))); to.String() != s.url+errorPage+"?reason=app" {
			t.Errorf("redirect_uri %q: sent to %s", uri, to)
		}
	}
	if to := b.open(a.authURL(oauth2.SetAuthURLParam("redirect_uri", ""))); to.String() != s.url+errorPage {
		t.Errorf("no redirect_uri: sent to %s", to)
	}
	unknown := a
	unknown.ClientID = uuid.NewString()
	if to := b.open(unknown.authURL()); to.String() != s.url+errorPage+"?reason=app" {
		t.Errorf("unknown app: sent to %s", to)
	}
}

func TestRefusedRequests(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)

	for name, tc := range map[string]struct {
		url  string
		want string
	}{
		"no PKCE":        {a.AuthCodeURL("x"), "invalid_request"},
		"plain PKCE":     {a.authURL(oauth2.SetAuthURLParam("code_challenge_method", "plain")), "invalid_request"},
		"unnamed method": {a.AuthCodeURL("x", oauth2.SetAuthURLParam("code_challenge", verifier)), "invalid_request"},
		"no openid":      {a.authURL(oauth2.SetAuthURLParam("scope", "email")), "invalid_scope"},
		"bad mode":       {a.authURL(oauth2.SetAuthURLParam("response_mode", "carrier-pigeon")), "invalid_request"},
		"huge state":     {a.authURL(oauth2.SetAuthURLParam("state", strings.Repeat("x", maxOpaque+1))), "invalid_request"},
	} {
		to := b.open(tc.url)
		if q := to.Query(); q.Get("error") != tc.want || q.Has("code") {
			t.Errorf("%s: sent to %s", name, to)
		}
	}

	if to := b.open(a.authURL(oauth2.SetAuthURLParam("response_type", "id_token"))); to.String() != s.url+errorPage+"?reason=app" {
		t.Errorf("implicit flow: sent to %s", to)
	}

	a.code(b)
	legacy := s.newApp(false)
	if to := b.open(legacy.AuthCodeURL("x")); to.Query().Get("code") == "" {
		t.Errorf("app without PKCE: sent to %s", to)
	}
}

// A request's ID is in the address bar, so an attacker who starts one and gets
// someone else to finish it must not be able to collect the code.
func TestFinishedRequestCantBePickedUp(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	victim, attacker := s.newBrowser(), s.newBrowser()
	next := attacker.open(a.authURL()).Query().Get("next")
	victim.signIn(s.user)
	if to := victim.open(s.url + next); to.Query().Get("code") == "" {
		t.Fatalf("victim sent to %s", to)
	}

	attacker.signIn(s.newUser())
	for _, b := range []browser{attacker, victim} {
		if to := b.open(s.url + next); to.String() != s.url+errorPage+"?reason=expired" {
			t.Errorf("sent to %s", to)
		}
	}
	id := s.at(next).Query().Get("request")
	if status, _, _ := attacker.get(s.url + "/authorize/callback?id=" + id); status != http.StatusNotFound {
		t.Errorf("the library's callback answered %d", status)
	}
}

func TestExpiredRequest(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()
	next := b.open(a.authURL()).Query().Get("next")
	s.exec(`UPDATE auth_requests SET expires_at = now() WHERE id = $1`, s.at(next).Query().Get("request"))
	b.signIn(s.user)
	for _, path := range []string{next, auth.ContinuePath, auth.ContinuePath + "?request=nope"} {
		if to := b.open(s.url + path); to.String() != s.url+errorPage+"?reason=expired" {
			t.Errorf("%s: sent to %s", path, to)
		}
	}
}

func TestAppsCantUseEachOthersTokens(t *testing.T) {
	s := newServer(t)
	a, other := s.newApp(true), s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)

	_, err := other.exchange(a.code(b))
	a.wantRefused(err, "invalid_grant")

	tok := a.tokens()
	_, err = other.refresh(tok.RefreshToken)
	a.wantRefused(err, "invalid_grant")
	other.revoke(tok.AccessToken)
	other.revoke(tok.RefreshToken)
	a.wantWorking(tok)

	wrong := a
	wrong.ClientSecret = other.ClientSecret
	_, err = wrong.refresh(tok.RefreshToken)
	a.wantRefused(err, "invalid_client")
	a.mustRefresh(tok.RefreshToken)
}

func (s *server) form(path string, form url.Values) *http.Request {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), http.MethodPost, s.url+path, strings.NewReader(form.Encode()))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func (a testApp) revoke(token string, extra ...string) int {
	a.t.Helper()
	form := url.Values{"token": {token}}
	if len(extra) == 2 {
		form.Set(extra[0], extra[1])
	}
	req := a.form("/revoke", form)
	req.SetBasicAuth(a.ClientID, a.ClientSecret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestRevoke(t *testing.T) {
	a := newServer(t).newApp(true)
	tok := a.tokens()
	if status := a.revoke(tok.AccessToken); status != http.StatusOK {
		t.Errorf("status = %d", status)
	}
	if _, err := a.userInfo(tok); err == nil {
		t.Error("access token still works")
	}
	next := a.mustRefresh(tok.RefreshToken)
	if status := a.revoke(next.RefreshToken, "token_type_hint", "access_token"); status != http.StatusOK {
		t.Errorf("status = %d", status)
	}
	a.wantEnded(next)
}

func TestTokensEndWithTheirSession(t *testing.T) {
	for name, sql := range map[string]string{
		"disabled account": `UPDATE users SET disabled = true WHERE id = $1`,
		"ended session":    `DELETE FROM sessions WHERE user_id = $1`,
		"expired session":  `UPDATE sessions SET expires_at = now() WHERE user_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			a := newServer(t).newApp(true)
			b := a.newBrowser()
			b.signIn(a.user)
			tok, code := a.tokens(), a.code(b)
			a.exec(sql, a.user.ID)
			a.wantEnded(tok)
			_, err := a.exchange(code)
			a.wantRefused(err, "invalid_grant")
			if to := b.open(a.authURL()); to.Path != loginPage {
				t.Errorf("sent to %s", to)
			}
		})
	}
}

func TestUnverifiedEmail(t *testing.T) {
	a := newServer(t).newApp(true)
	b := a.newBrowser()
	b.signIn(a.user)
	a.exec(`UPDATE users SET email_verified_at = NULL WHERE id = $1`, a.user.ID)
	if to := b.open(a.authURL()); to.Path != verifyPage || !strings.HasPrefix(to.Query().Get("next"), auth.ContinuePath) {
		t.Errorf("sent to %s", to)
	}
	if to := b.open(a.authURL(oauth2.SetAuthURLParam("prompt", "none"))); to.Query().Get("error") != "interaction_required" {
		t.Errorf("sent to %s", to)
	}
}

func TestSignInAgain(t *testing.T) {
	a := newServer(t).newApp(true)
	none := oauth2.SetAuthURLParam("prompt", "none")
	refused := func(t *testing.T, b browser, opts ...oauth2.AuthCodeOption) {
		t.Helper()
		if to := b.open(a.authURL(append(opts, none)...)); to.Query().Get("error") != "login_required" {
			t.Errorf("sent to %s", to)
		}
	}

	t.Run("prompt=none", func(t *testing.T) {
		b := a.newBrowser()
		refused(t, b)
		b.signIn(a.user)
		a.code(b, none)
	})
	for name, opt := range map[string]oauth2.AuthCodeOption{
		"prompt=login": oauth2.SetAuthURLParam("prompt", "login"),
		"max_age=0":    oauth2.SetAuthURLParam("max_age", "0"),
		"max_age=60":   oauth2.SetAuthURLParam("max_age", "60"),
	} {
		t.Run(name, func(t *testing.T) {
			b := a.newBrowser()
			b.signIn(a.user)
			tok, err := a.exchange(a.code(b))
			if err != nil {
				t.Fatal(err)
			}
			a.exec(`UPDATE sessions SET signed_in_at = now() - interval '2 minutes' WHERE user_id = $1`, a.user.ID)
			login := b.open(a.authURL(opt))
			if login.Path != loginPage || login.Query().Get("again") != "1" {
				t.Fatalf("sent to %s", login)
			}
			next := a.url + login.Query().Get("next")
			if to := b.open(next); to.Path != loginPage {
				t.Errorf("continued without signing in: sent to %s", to)
			}
			b.signIn(a.user)
			if to := b.open(next); to.Query().Get("code") == "" {
				t.Errorf("sent to %s", to)
			}
			// It's still the same session, so their other apps stay signed in.
			a.wantWorking(tok)
		})
	}
	t.Run("as someone else", func(t *testing.T) {
		b := a.newBrowser()
		b.signIn(a.user)
		tok, err := a.exchange(a.code(b))
		if err != nil {
			t.Fatal(err)
		}
		_, raw := a.idToken(tok)
		hint := oauth2.SetAuthURLParam("id_token_hint", raw)
		a.code(b, none, hint)

		other := a.newBrowser()
		other.signIn(a.newUser())
		refused(t, other, hint)
		login := other.open(a.authURL(hint))
		if login.Path != loginPage || login.Query().Get("again") != "1" {
			t.Fatalf("sent to %s", login)
		}
		other.signIn(a.newUser())
		if to := other.open(a.url + login.Query().Get("next")); to.Query().Get("error") != "login_required" {
			t.Errorf("sent to %s", to)
		}
	})
}

func TestSignOutNeedsProof(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)
	tok, err := a.exchange(a.code(b))
	if err != nil {
		t.Fatal(err)
	}
	_, raw := a.idToken(tok)
	endSession := func(v url.Values) string { return b.open(s.url + "/end_session?" + v.Encode()).String() }

	forged := raw[:strings.LastIndex(raw, ".")+1] + base64.RawURLEncoding.EncodeToString(make([]byte, 256))
	for name, tc := range map[string]struct {
		query url.Values
		want  string
	}{
		"no hint":              {nil, s.url + signOutPage},
		"an app's ID only":     {url.Values{"client_id": {a.ClientID}, "post_logout_redirect_uri": {signedOut}}, s.url + signOutPage},
		"forged hint":          {url.Values{"id_token_hint": {forged}, "post_logout_redirect_uri": {signedOut}}, s.url + signOutPage},
		"unregistered address": {url.Values{"id_token_hint": {raw}, "post_logout_redirect_uri": {"https://evil.example"}}, s.url + errorPage + "?reason=sign-out"},
		"sign-in address":      {url.Values{"id_token_hint": {raw}, "post_logout_redirect_uri": {callback}}, s.url + errorPage + "?reason=sign-out"},
	} {
		if to := endSession(tc.query); to != tc.want {
			t.Errorf("%s: sent to %s", name, to)
		}
	}
	a.wantWorking(tok)

	if to := endSession(url.Values{"id_token_hint": {raw}}); to != s.url+signedOutPage {
		t.Errorf("sent to %s", to)
	}
	a.wantEnded(tok)
	// Signing out twice is fine.
	if to := endSession(url.Values{"id_token_hint": {raw}, "post_logout_redirect_uri": {signedOut}}); to != signedOut {
		t.Errorf("sent to %s", to)
	}
}

// Apps keep ID tokens for long, and in more places than they should.
func TestOldIDTokenCantSignSomeoneOut(t *testing.T) {
	s := newServer(t)
	a, other := s.newApp(true), s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)
	old, err := a.exchange(a.code(b))
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := other.exchange(other.code(b))
	if err != nil {
		t.Fatal(err)
	}
	_, raw := a.idToken(old)

	// Without the session's own cookie, it only ends this app's sign-in.
	hint := s.url + "/end_session?id_token_hint=" + raw
	if to := s.newBrowser().open(hint); to.Path != signedOutPage {
		t.Errorf("sent to %s", to)
	}
	a.wantEnded(old)
	other.wantWorking(theirs)
	a.code(b)

	later := s.newBrowser()
	later.signIn(s.user)
	if to := later.open(hint); to.Path != signOutPage {
		t.Errorf("with a newer session: sent to %s", to)
	}
	a.code(later)
}

func TestSignInsFromOneAddressAreLimited(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()
	for range maxSignIns - 1 {
		if status, _, _ := b.get(s.url + "/authorize"); status == http.StatusTooManyRequests {
			t.Fatal("limited too early")
		}
	}
	if to := b.open(a.authURL()); to.Path != loginPage {
		t.Errorf("sent to %s", to)
	}
	if status, _, _ := b.get(a.authURL()); status != http.StatusTooManyRequests {
		t.Errorf("status = %d", status)
	}
	// That was someone else on the network, for whoever is signed in.
	b.signIn(s.user)
	a.code(b)
	// A new session doesn't start over.
	for range maxSignIns {
		s.p.signIns.AllowKey("user " + s.user.ID.String())
	}
	b.signIn(s.user)
	if status, _, _ := b.get(a.authURL()); status != http.StatusTooManyRequests {
		t.Errorf("in a new session: status = %d", status)
	}
}

func TestAbandonedSignInsAreDeleted(t *testing.T) {
	s := newServerIn(t, newSchema(t))
	a := s.newApp(true)
	b := s.newBrowser()
	b.open(a.authURL())
	b.signIn(s.user)
	a.code(b)
	s.exec(`UPDATE auth_requests SET expires_at = now() - interval '1 second'`)
	b.open(a.authURL())
	var finished, open int
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE expires_at < now()), count(*) FILTER (WHERE expires_at > now())
		FROM auth_requests`).Scan(&finished, &open); err != nil {
		t.Fatal(err)
	}
	// The finished one stays, to notice its code being used again.
	if finished != 1 || open != 1 {
		t.Errorf("%d expired and %d new requests", finished, open)
	}
}

// Browsers leave our cookie off a form from another site, so answering one
// directly would say someone signed out when they hadn't.
func TestPostedSignOutIsAskedAgain(t *testing.T) {
	s := newServer(t)
	res, err := s.newBrowser().client.Do(s.form("/end_session", url.Values{"client_id": {"x"}}))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || loc != "/end_session?client_id=x" {
		t.Errorf("%s to %s", res.Status, loc)
	}
}

func TestOversizedRequestsAreTurnedAway(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()
	if status, _, _ := b.get(a.authURL(oauth2.SetAuthURLParam("x", strings.Repeat("x", maxRequest)))); status != http.StatusRequestURITooLong {
		t.Errorf("status = %d", status)
	}
	next := b.open(a.authURL(oauth2.SetAuthURLParam("scope", strings.Repeat("openid email ", 50)))).Query().Get("next")
	id, err := uuid.Parse(s.at(next).Query().Get("request"))
	if err != nil {
		t.Fatal(err)
	}
	row, err := s.q.GetOpenAuthRequest(t.Context(), id)
	if err != nil || fmt.Sprint(row.Scopes) != "[openid email]" {
		t.Errorf("scopes = %v, %v", row.Scopes, err)
	}
}

func TestOnlyOfferedEndpointsAreServed(t *testing.T) {
	s := newServer(t)
	_, _, body := s.newBrowser().get(s.url + "/.well-known/openid-configuration")
	for _, word := range []string{"introspect", "device", "implicit", "jwt-bearer", "token-exchange", "phone", "address", `"none"`} {
		if strings.Contains(body, word) {
			t.Errorf("discovery mentions %s: %s", word, body)
		}
	}
	a := s.newApp(true)
	for _, grant := range []string{
		"client_credentials", "urn:ietf:params:oauth:grant-type:jwt-bearer",
		"urn:ietf:params:oauth:grant-type:token-exchange", "urn:ietf:params:oauth:grant-type:device_code",
	} {
		_, err := a.Exchange(t.Context(), "", oauth2.SetAuthURLParam("grant_type", grant))
		a.wantRefused(err, "unsupported_grant_type")
	}
}

// setAccess is one transaction, like in the app. Tests of other packages share
// the database and end the sign-ins of anyone they see without a role.
func (a testApp) setAccess(u db.User, allowed bool, roles ...string) {
	a.t.Helper()
	id := uuid.MustParse(a.ClientID)
	ctx := a.t.Context()
	if err := pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error {
		q := a.q.WithTx(tx)
		if err := q.DeleteUserAccess(ctx, db.DeleteUserAccessParams{AppID: id, UserID: u.ID}); err != nil {
			return err
		}
		if err := q.SaveUserAccess(ctx, db.SaveUserAccessParams{AppID: id, UserID: u.ID, Allowed: allowed}); err != nil {
			return err
		}
		for i, key := range roles {
			if err := q.SaveAppRole(ctx, db.SaveAppRoleParams{AppID: id, Key: key, Label: key, Permissions: []string{}, Position: int32(i)}); err != nil {
				return err
			}
			if err := q.AddUserRole(ctx, db.AddUserRoleParams{AppID: id, UserID: u.ID, Role: key}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		a.t.Fatal(err)
	}
}

// wantRoles checks both places an app can read them.
func (a testApp) wantRoles(tok *oauth2.Token, want ...string) {
	a.t.Helper()
	id, _ := a.idToken(tok)
	info, err := a.userInfo(tok)
	if err != nil {
		a.t.Fatal(err)
	}
	for from, read := range map[string]func(any) error{"ID token": id.Claims, "userinfo": info.Claims} {
		var claims struct {
			Roles []string `json:"roles"`
		}
		if err := read(&claims); err != nil {
			a.t.Fatal(err)
		}
		// Never null, which apps would have to handle apart from an empty list.
		if claims.Roles == nil || !slices.Equal(claims.Roles, want) {
			a.t.Errorf("roles in the %s = %#v, want %q", from, claims.Roles, want)
		}
	}
}

func TestAppGetsRoles(t *testing.T) {
	a := newServer(t).newApp(true)
	a.wantRoles(a.tokens())
	a.setAccess(a.user, true, "labeler")
	tok := a.tokens()
	a.wantRoles(tok, "labeler")

	// A new role reaches the app the next time it refreshes. Losing one ends the
	// sign-in.
	a.setAccess(a.user, true, "labeler", "admin")
	a.wantRoles(a.mustRefresh(tok.RefreshToken), "labeler", "admin")
}

func TestAppGetsOnlySharedAttributes(t *testing.T) {
	a := newServer(t).newApp(true)
	name := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	for _, shared := range []bool{true, false} {
		key := fmt.Sprintf("%s_%t", name, shared)
		row, err := a.q.CreateAttribute(t.Context(), db.CreateAttributeParams{Key: key, Label: key, Type: "number", Choices: []string{}, Shared: shared})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = a.q.DeleteAttribute(context.Background(), row.ID) })
		if err := a.q.SetUserAttribute(t.Context(), db.SetUserAttributeParams{UserID: a.user.ID, AttributeID: row.ID, Value: []byte("2027")}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(a testApp) map[string]any {
		info, err := a.userInfo(a.tokens())
		if err != nil {
			t.Fatal(err)
		}
		var claims struct {
			Attributes map[string]any `json:"attributes"`
		}
		if err := info.Claims(&claims); err != nil {
			t.Fatal(err)
		}
		return claims.Attributes
	}
	if got := read(a); len(got) != 1 || got[name+"_true"] != 2027.0 {
		t.Errorf("attributes = %v", got)
	}
	a.Scopes = []string{oidc.ScopeOpenID}
	if got := read(a); got != nil {
		t.Errorf("attributes without the profile scope = %v", got)
	}
}

func TestNoAccess(t *testing.T) {
	a := newServer(t).newApp(true)
	b := a.newBrowser()
	b.signIn(a.user)
	a.setAccess(a.user, false)

	page := b.open(a.authURL())
	if page.Path != noAccessPage {
		t.Fatalf("sent to %s", page)
	}
	if back := b.open(a.authURL(oauth2.SetAuthURLParam("prompt", "none"))); back.Query().Get("error") != "access_denied" {
		t.Errorf("silent sign-in: sent to %s", back)
	}

	// Another account can carry on with the same request.
	b.signIn(a.newUser())
	if back := b.open(a.url + page.Query().Get("next")); back.Query().Get("code") == "" {
		t.Errorf("another account: sent to %s", back)
	}
}

func TestLosingAccessEndsTokens(t *testing.T) {
	a := newServer(t).newApp(true)
	tok := a.tokens()
	b := a.newBrowser()
	b.signIn(a.user)
	code := a.code(b)
	a.setAccess(a.user, false)
	a.wantEnded(tok)
	_, err := a.exchange(code)
	a.wantRefused(err, "invalid_grant")
}

func TestOnlyItsOwnIDTokenIsAHint(t *testing.T) {
	s := newServer(t)
	a, other := s.newApp(true), s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)
	mine, err := a.exchange(a.code(b))
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := other.exchange(other.code(b))
	if err != nil {
		t.Fatal(err)
	}
	id, own := a.idToken(mine)
	_, others := other.idToken(theirs)
	var claims struct {
		SessionID uuid.UUID `json:"sid"`
	}
	if err := id.Claims(&claims); err != nil {
		t.Fatal(err)
	}
	logout, err := s.p.logoutToken(SignOutArgs{AppID: uuid.MustParse(a.ClientID), UserID: s.user.ID, SessionID: claims.SessionID})
	if err != nil {
		t.Fatal(err)
	}

	for name, hint := range map[string]string{"another app's": others, "a logout token": logout} {
		to := b.open(a.authURL(oauth2.SetAuthURLParam("id_token_hint", hint)))
		if got := to.Query().Get("error"); got != "login_required" {
			t.Errorf("signing in with %s: sent to %s", name, to)
		}
	}
	a.code(b, oauth2.SetAuthURLParam("id_token_hint", own))
	if to := b.open(s.url + "/end_session?id_token_hint=" + logout); to.Path != signOutPage {
		t.Errorf("signing out with a logout token: sent to %s", to)
	}
	other.wantWorking(theirs)
}

func TestAppCantRefreshForever(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	tok := a.tokens()
	for range maxRefreshes - 1 {
		tok = a.mustRefresh(tok.RefreshToken)
	}
	_, err := a.refresh(tok.RefreshToken)
	var refused *oauth2.RetrieveError
	if !errors.As(err, &refused) || refused.Response.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("err = %v", err)
	}
	// It isn't told the token is bad, and can use it later.
	s.exec(`UPDATE refresh_tokens SET created_at = now() - interval '2 hours'
		WHERE app_session_id = (SELECT app_session_id FROM refresh_tokens WHERE token_hash = $1)`, hashToken(tok.RefreshToken))
	a.mustRefresh(tok.RefreshToken)
}

func TestPagesCantUseUpSignIns(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	for _, tt := range []struct {
		dest, site string
		status     int
	}{
		{"image", "cross-site", http.StatusBadRequest},
		{"empty", "cross-site", http.StatusBadRequest},
		{"iframe", "cross-site", http.StatusBadRequest},
		{"iframe", "same-site", http.StatusFound},
		{"document", "cross-site", http.StatusFound},
	} {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, a.authURL(), nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Sec-Fetch-Dest", tt.dest)
		r.Header.Set("Sec-Fetch-Site", tt.site)
		w := httptest.NewRecorder()
		s.p.authorize(w, r.WithContext(op.ContextWithIssuer(r.Context(), s.url)))
		if w.Code != tt.status {
			t.Errorf("%s %s: status = %d, want %d", tt.site, tt.dest, w.Code, tt.status)
		}
	}
}

// A copy of the cookie can be checked just before its owner signs in again.
func TestAppSignInEndsWithTheOldCookie(t *testing.T) {
	s := newServer(t)
	a := s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)
	page, _, _ := b.get(a.authURL())
	if page != http.StatusFound {
		t.Fatalf("status = %d", page)
	}
	var id uuid.UUID
	var sess auth.Session
	if err := s.pool.QueryRow(t.Context(), `SELECT r.id FROM auth_requests r WHERE r.app_id = $1`, a.ClientID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(t.Context(), `SELECT id, signed_in_at FROM sessions WHERE user_id = $1`, s.user.ID).Scan(&sess.ID, &sess.SignedInAt); err != nil {
		t.Fatal(err)
	}
	sess.User = s.user
	row, err := s.q.GetOpenAuthRequest(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	s.exec(`UPDATE sessions SET signed_in_at = signed_in_at + interval '1 second' WHERE id = $1`, sess.ID)
	if _, err := s.p.finish(t.Context(), authRequest{row: row}, sess); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("err = %v", err)
	}
	sess.SignedInAt = sess.SignedInAt.Add(time.Second)
	if _, err := s.p.finish(t.Context(), authRequest{row: row}, sess); err != nil {
		t.Errorf("with the new cookie: %v", err)
	}
}

func TestAppSignInsDontPileUp(t *testing.T) {
	s := newServerIn(t, newSchema(t))
	l, other := s.newListener(), s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)
	elsewhere, err := other.exchange(other.code(b))
	if err != nil {
		t.Fatal(err)
	}
	first, err := l.exchange(l.code(b))
	if err != nil {
		t.Fatal(err)
	}
	for range maxAppSignIns - 1 {
		l.code(b)
	}
	l.wantWorking(first)
	last, err := l.exchange(l.code(b))
	if err != nil {
		t.Fatal(err)
	}
	l.wantEnded(first)
	l.wantWorking(last)
	other.wantWorking(elsewhere)
	// The person is still signed in, so the app isn't told otherwise.
	if out, err := s.q.TakeSignOuts(t.Context()); err != nil || len(out) != 0 {
		t.Errorf("sign-outs = %v, %v", out, err)
	}
}
