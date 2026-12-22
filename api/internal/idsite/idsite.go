// Package idsite signs people in to the account site through the sign-in site,
// with the same OpenID flow as any other app.
package idsite

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	callbackPath = "/sign-in/callback"
	failedPage   = "/error?reason=sign-in"
	// cookiePrefix is followed by the sign-in's state, so sign-ins in several
	// tabs don't replace each other.
	cookiePrefix = "id_sign_in_"
	cookieTTL    = 600
	maxNext      = 1024
)

type Options struct {
	// SignInURL and AccountURL are where browsers reach each site.
	SignInURL  string
	AccountURL string
	Cookies    auth.Cookies
	// SignIn serves the sign-in site. It is called directly, since its public
	// address may not be reachable from here.
	SignIn http.Handler
}

type Handler struct {
	opts     Options
	q        *db.Queries
	client   *http.Client
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func New(ctx context.Context, pool *pgxpool.Pool, opts Options) (*Handler, error) {
	callback := opts.AccountURL + callbackPath
	clientID, secret, err := app.ConnectInternal(ctx, pool, callback)
	if err != nil {
		return nil, fmt.Errorf("connect the account site: %w", err)
	}
	client := &http.Client{Transport: direct{opts.SignIn}}
	provider := (&oidc.ProviderConfig{
		IssuerURL:  opts.SignInURL,
		AuthURL:    opts.SignInURL + "/authorize",
		TokenURL:   opts.SignInURL + "/oauth/token",
		JWKSURL:    opts.SignInURL + "/keys",
		Algorithms: []string{oidc.RS256},
	}).NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), client))
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	return &Handler{
		opts:   opts,
		q:      db.New(pool),
		client: client,
		oauth: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: secret,
			Endpoint:     endpoint,
			RedirectURL:  callback,
			Scopes:       []string{oidc.ScopeOpenID},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
	}, nil
}

// Register adds the sign-in endpoints to the account site's mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /sign-in", h.signIn)
	mux.HandleFunc("GET "+callbackPath, h.callback)
}

// localPath returns next if it is a page on this site, and "/" otherwise.
func localPath(next string) string {
	u, err := url.Parse(next)
	if err != nil || len(next) > maxNext || u.Scheme != "" || u.Host != "" ||
		!strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return "/"
	}
	return next
}

func (h *Handler) cookie(state, value string, maxAge int) *http.Cookie {
	//nolint:gosec // Secure is off only when the app is served over plain HTTP
	return &http.Cookie{
		Name:     h.opts.Cookies.Name(cookiePrefix + state),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.opts.Cookies.Secure,
		// Lax, not Strict, so it survives the redirect back.
		SameSite: http.SameSiteLaxMode,
	}
}

// signIn starts signing in. With again=1, someone who is signed in already has
// to do it again, which is how people without a password prove who they are.
func (h *Handler) signIn(w http.ResponseWriter, r *http.Request) {
	state, nonce, verifier := rand.Text(), rand.Text(), oauth2.GenerateVerifier()
	next := base64.RawURLEncoding.EncodeToString([]byte(localPath(r.URL.Query().Get("next"))))
	http.SetCookie(w, h.cookie(state, nonce+"."+verifier+"."+next, cookieTTL))
	w.Header().Set("Cache-Control", "no-store")
	params := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
	if r.URL.Query().Get("again") == "1" {
		params = append(params, oauth2.SetAuthURLParam("prompt", "login"))
	}
	http.Redirect(w, r, h.oauth.AuthCodeURL(state, params...), http.StatusSeeOther)
}

func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	state := r.URL.Query().Get("state")
	c, err := r.Cookie(h.opts.Cookies.Name(cookiePrefix + state))
	if err != nil {
		// Started in another browser, or took too long.
		http.Redirect(w, r, failedPage, http.StatusSeeOther)
		return
	}
	http.SetCookie(w, h.cookie(state, "", -1))
	session, next, err := h.finish(r, c.Value)
	if err != nil {
		slog.WarnContext(r.Context(), "sign in to the account site", "err", err)
		http.Redirect(w, r, failedPage, http.StatusSeeOther)
		return
	}
	http.SetCookie(w, session)
	//nolint:gosec // localPath checked it, and only this browser could change it
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (h *Handler) finish(r *http.Request, saved string) (session *http.Cookie, next string, err error) {
	parts := strings.Split(saved, ".")
	if len(parts) != 3 {
		return nil, "", errors.New("the saved sign-in is damaged")
	}
	nonce, verifier := parts[0], parts[1]
	rawNext, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, "", fmt.Errorf("read next: %w", err)
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		return nil, "", fmt.Errorf("refused: %s: %s", e, q.Get("error_description"))
	}
	ctx := oidc.ClientContext(r.Context(), h.client)
	token, err := h.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, "", fmt.Errorf("exchange code: %w", err)
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := h.verifier.Verify(ctx, raw)
	if err != nil {
		return nil, "", fmt.Errorf("check ID token: %w", err)
	}
	if id.Nonce != nonce {
		return nil, "", errors.New("the ID token is for another sign-in")
	}
	var claims struct {
		SessionID uuid.UUID `json:"sid"`
		UserID    uuid.UUID `json:"sub"`
		AuthTime  int64     `json:"auth_time"`
	}
	if err := id.Claims(&claims); err != nil {
		return nil, "", fmt.Errorf("read ID token: %w", err)
	}
	session, err = h.opts.Cookies.StartAccountSession(ctx, h.q, claims.SessionID, claims.UserID, time.Unix(claims.AuthTime, 0), r.Header)
	return session, localPath(string(rawNext)), err
}

// direct answers requests with a handler in this process.
type direct struct{ handler http.Handler }

func (d direct) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(auth.WithSite(r.Context(), auth.SignInSite))
	if r.Body == nil {
		r.Body = http.NoBody
	}
	w := &recorder{status: http.StatusOK, header: http.Header{}}
	d.handler.ServeHTTP(w, r)
	return &http.Response{
		Status:        http.StatusText(w.status),
		StatusCode:    w.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        w.header,
		Body:          io.NopCloser(&w.body),
		ContentLength: int64(w.body.Len()),
		Request:       r,
	}, nil
}

type recorder struct {
	status int
	header http.Header
	body   bytes.Buffer
}

func (w *recorder) Header() http.Header         { return w.header }
func (w *recorder) WriteHeader(status int)      { w.status = status }
func (w *recorder) Write(b []byte) (int, error) { return w.body.Write(b) }
