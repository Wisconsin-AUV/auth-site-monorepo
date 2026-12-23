// Command testapp is a small app that signs people in with Wisconsin AUV Auth,
// for trying the OpenID provider by hand. `just testapp` connects and runs it.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	addr       = "localhost:3002"
	home       = "http://" + addr + "/"
	cookieName = "testapp"
)

//go:embed page.html
var files embed.FS

var page = template.Must(template.ParseFS(files, "page.html"))

// roles are the app's own, lowest first. Admins of Wisconsin AUV Auth decide who
// has them.
const roles = `{"roles": [
	{"key": "labeler", "label": "Labeler", "permissions": ["View videos", "Label clips"]},
	{"key": "developer", "label": "Developer", "permissions": ["Upload, edit, and delete videos"]},
	{"key": "admin", "label": "Admin", "permissions": ["Everything a developer can do", "Change the app's settings"]}
]}`

// preferences are the ones it shares with other apps, besides the theme. Another
// app that sends time_format gets the same value.
const preferences = `{"preferences": [
	{"key": "time_format", "label": "Time format", "type": "choice", "default": "12h", "choices": [
		{"value": "12h", "label": "1:30 PM"},
		{"value": "24h", "label": "13:30"}
	]}
]}`

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("usage: testapp <file from `auth app create --json`>")
	}
	raw, err := os.ReadFile(os.Args[1]) //nolint:gosec // whoever runs this picks the file
	if err != nil {
		return err
	}
	var saved struct {
		Issuer       string `json:"issuer"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		return fmt.Errorf("read %s: %w", os.Args[1], err)
	}
	provider, err := oidc.NewProvider(context.Background(), saved.Issuer)
	if err != nil {
		return fmt.Errorf("is Wisconsin AUV Auth running? %w", err)
	}
	var found struct {
		EndSession string `json:"end_session_endpoint"`
	}
	if err := provider.Claims(&found); err != nil {
		return err
	}
	for what, list := range map[string]string{"roles": roles, "preferences": preferences} {
		if err := send(saved.Issuer+"/api/app/"+what, saved.ClientID, saved.ClientSecret, list); err != nil {
			return fmt.Errorf("send %s: %w", what, err)
		}
	}
	a := &app{
		issuer:     saved.Issuer,
		provider:   provider,
		endSession: found.EndSession,
		oauth: oauth2.Config{
			ClientID:     saved.ClientID,
			ClientSecret: saved.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  home + "callback",
			Scopes:       []string{oidc.ScopeOpenID, "profile", "email", oidc.ScopeOfflineAccess},
		},
		visitors: map[string]*visitor{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.home)
	mux.HandleFunc("GET /sign-in", a.signIn)
	mux.HandleFunc("GET /callback", a.callback)
	mux.HandleFunc("POST /refresh", a.refresh)
	mux.HandleFunc("POST /preferences", a.savePreferences)
	mux.HandleFunc("POST /sign-out", a.signOut)
	mux.HandleFunc("POST /backchannel-logout", a.backchannelLogout)
	log.Printf("Open %s", home)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return srv.ListenAndServe()
}

func send(to, clientID, secret, list string) error {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPut, to, strings.NewReader(list))
	if err != nil {
		return err
	}
	req.SetBasicAuth(clientID, secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(res.Body)
		return fmt.Errorf("%s: %s", res.Status, body)
	}
	return nil
}

type app struct {
	issuer     string
	provider   *oidc.Provider
	endSession string
	oauth      oauth2.Config

	mu       sync.Mutex
	visitors map[string]*visitor
}

// visitor is one browser. The secrets stay here and only its cookie goes out.
type visitor struct {
	state, nonce, verifier string

	// sessionID is the session they signed in from, which every browser signed in
	// from it shares.
	sessionID string
	token     *oauth2.Token
	idToken   string
	Roles     []string
	// Preferences are asked for on every page, since another app or the account
	// page can change them.
	Preferences struct {
		Theme      string `json:"theme"`
		TimeFormat string `json:"time_format"`
	}
	Claims    string
	Profile   string
	Refreshes int
	Message   string
}

func (v *visitor) SignedIn() bool { return v.token != nil }

func (v *visitor) Expires() string {
	if v.Preferences.TimeFormat == "24h" {
		return v.token.Expiry.Format("15:04")
	}
	return v.token.Expiry.Format(time.Kitchen)
}

// visitor returns the browser's visitor with the app locked, and a function
// that unlocks it.
func (a *app) visitor(w http.ResponseWriter, r *http.Request) (*visitor, func()) {
	a.mu.Lock()
	if c, err := r.Cookie(cookieName); err == nil {
		if v, ok := a.visitors[c.Value]; ok {
			return v, a.mu.Unlock
		}
	}
	id, v := rand.Text(), &visitor{}
	a.visitors[id] = v
	//nolint:gosec // served over plain HTTP on localhost
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	return v, a.mu.Unlock
}

func (a *app) home(w http.ResponseWriter, r *http.Request) {
	v, done := a.visitor(w, r)
	defer done()
	if v.SignedIn() {
		// It still works with the last ones it got.
		if err := a.syncPreferences(r.Context(), v, http.MethodGet, nil); err != nil {
			log.Print(err)
		}
	}
	if err := page.Execute(w, v); err != nil {
		log.Print(err)
	}
	v.Message = ""
}

func (a *app) signIn(w http.ResponseWriter, r *http.Request) {
	v, done := a.visitor(w, r)
	defer done()
	v.state, v.nonce, v.verifier = rand.Text(), rand.Text(), oauth2.GenerateVerifier()
	opts := []oauth2.AuthCodeOption{oidc.Nonce(v.nonce), oauth2.S256ChallengeOption(v.verifier)}
	for _, name := range []string{"login_hint", "prompt"} {
		if value := r.URL.Query().Get(name); value != "" {
			opts = append(opts, oauth2.SetAuthURLParam(name, value))
		}
	}
	//nolint:gosec // only the query can be changed, and it's encoded
	http.Redirect(w, r, a.oauth.AuthCodeURL(v.state, opts...), http.StatusSeeOther)
}

func (a *app) callback(w http.ResponseWriter, r *http.Request) {
	v, done := a.visitor(w, r)
	defer done()
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	q := r.URL.Query()
	if v.state == "" || q.Get("state") != v.state {
		v.Message = "That sign-in wasn't started here."
		return
	}
	v.state = ""
	if e := q.Get("error"); e != "" {
		v.Message = e + ": " + q.Get("error_description")
		return
	}
	tok, err := a.oauth.Exchange(r.Context(), q.Get("code"), oauth2.VerifierOption(v.verifier))
	if err != nil {
		v.Message = err.Error()
		return
	}
	v.Refreshes = 0
	if err := a.load(r.Context(), v, tok); err != nil {
		v.Message = err.Error()
	}
}

// load checks the ID token and asks who the access token is for.
func (a *app) load(ctx context.Context, v *visitor, tok *oauth2.Token) error {
	raw, _ := tok.Extra("id_token").(string)
	id, err := a.provider.Verifier(&oidc.Config{ClientID: a.oauth.ClientID}).Verify(ctx, raw)
	if err != nil {
		return err
	}
	if id.Nonce != "" && id.Nonce != v.nonce {
		return errors.New("the ID token is for another sign-in")
	}
	info, err := a.provider.UserInfo(ctx, oauth2.StaticTokenSource(tok))
	if err != nil {
		return err
	}
	var claims, profile map[string]any
	var granted struct {
		Roles     []string `json:"roles"`
		SessionID string   `json:"sid"`
	}
	if err := errors.Join(id.Claims(&claims), id.Claims(&granted), info.Claims(&profile)); err != nil {
		return err
	}
	v.Roles, v.sessionID = granted.Roles, granted.SessionID
	v.token, v.idToken, v.Claims, v.Profile = tok, raw, pretty(claims), pretty(profile)
	return nil
}

// syncPreferences asks for the visitor's preferences, after changing the ones in
// changes if the method is PATCH.
func (a *app) syncPreferences(ctx context.Context, v *visitor, method string, changes map[string]string) error {
	body, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, a.issuer+"/api/preferences", bytes.NewReader(body))
	if err != nil {
		return err
	}
	v.token.SetAuthHeader(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(res.Body)
		return fmt.Errorf("preferences: %s: %s", res.Status, msg)
	}
	return json.NewDecoder(res.Body).Decode(&v.Preferences)
}

func (a *app) savePreferences(w http.ResponseWriter, r *http.Request) {
	v, done := a.visitor(w, r)
	defer done()
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	if !v.SignedIn() {
		return
	}
	changes := map[string]string{}
	for _, key := range []string{"theme", "time_format"} {
		if value := r.PostFormValue(key); value != "" {
			changes[key] = value
		}
	}
	if err := a.syncPreferences(r.Context(), v, http.MethodPatch, changes); err != nil {
		v.Message = err.Error()
	}
}

func pretty(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func (a *app) refresh(w http.ResponseWriter, r *http.Request) {
	v, done := a.visitor(w, r)
	defer done()
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	if !v.SignedIn() {
		return
	}
	tok, err := a.oauth.TokenSource(r.Context(), &oauth2.Token{RefreshToken: v.token.RefreshToken}).Token()
	if err == nil {
		err = a.load(r.Context(), v, tok)
	}
	if err != nil {
		*v = visitor{Message: "The sign-in ended: " + err.Error()}
		return
	}
	v.Refreshes++
	v.Message = "Got new tokens."
}

func (a *app) signOut(w http.ResponseWriter, r *http.Request) {
	v, done := a.visitor(w, r)
	defer done()
	q := url.Values{"id_token_hint": {v.idToken}, "post_logout_redirect_uri": {home}}
	*v = visitor{Message: "You signed out."}
	http.Redirect(w, r, a.endSession+"?"+q.Encode(), http.StatusSeeOther)
}

// backchannelLogout is told by Wisconsin AUV Auth, not a browser, that a session
// has ended.
func (a *app) backchannelLogout(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	token, err := a.provider.Verifier(&oidc.Config{ClientID: a.oauth.ClientID}).VerifyLogout(r.Context(), r.PostFormValue("logout_token"))
	if err != nil {
		log.Printf("refused a sign-out: %v", err)
		http.Error(w, "invalid logout_token", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, v := range a.visitors {
		if v.SignedIn() && v.sessionID == token.SessionID {
			*v = visitor{Message: "Wisconsin AUV Auth signed you out at " + time.Now().Format(time.TimeOnly) + "."}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
