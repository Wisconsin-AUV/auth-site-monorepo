// Package openid makes this server an OpenID provider that other apps sign
// people in through. github.com/zitadel/oidc does the protocol. This package
// stores its state, connects it to our sessions, and serves only the endpoints
// we use.
package openid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/preference"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/seal"
)

var (
	scopes        = []string{oidc.ScopeOpenID, oidc.ScopeProfile, oidc.ScopeEmail, oidc.ScopeOfflineAccess}
	responseModes = []string{string(oidc.ResponseModeQuery), string(oidc.ResponseModeFragment), string(oidc.ResponseModeFormPost)}
	claims        = []string{
		"iss", "sub", "aud", "azp", "exp", "iat", "auth_time", "amr", "nonce", "sid", "at_hash", "c_hash",
		"name", "preferred_username", "email", "email_verified", "roles", "attributes", "preferences",
	}
)

const (
	// maxRequest limits a query or a form, since anyone can have us store and
	// log parts of one.
	maxRequest = 16 << 10
	// maxOpaque limits the values an app gives us to store and hand back.
	maxOpaque = 1024
	// maxChallenge is far over the 43 characters of an S256 code challenge.
	maxChallenge = 128
	// maxSignIns is how many sign-ins one address can start in requestTTL. Each
	// is stored until then, and starting one doesn't take an account. It has
	// to fit a whole team on one network.
	maxSignIns = 600
	// maxAppSignIns is how many sign-ins to one app a session keeps.
	maxAppSignIns = 20

	// Pages in the web app.
	loginPage     = "/login"
	verifyPage    = "/verify"
	errorPage     = "/error"
	noAccessPage  = "/no-access"
	signOutPage   = "/sign-out"
	signedOutPage = "/signed-out"
)

type Options struct {
	// Issuer is the address apps know this server by.
	Issuer string
	// EncryptionKey protects signing keys and access tokens.
	EncryptionKey []byte
	Cookies       auth.Cookies
	// RequireVerifiedEmail is whether an account has to verify its email before
	// it can sign in to apps.
	RequireVerifiedEmail func() bool
	// ClientIPHeader is trusted for the client's address when it isn't empty.
	ClientIPHeader func() string
}

// Provider embeds the library's, whose methods it is configured through. The
// library's own router isn't used: it would also serve endpoints we don't
// offer, and one that hands a finished sign-in to anyone with its request ID.
type Provider struct {
	*op.Provider
	opts    Options
	pool    *pgxpool.Pool
	q       *db.Queries
	storage *storage
	keys    *keyring
	signIns *auth.RequestLimit
	saves   *auth.RequestLimit
}

func New(ctx context.Context, pool *pgxpool.Pool, opts Options) (*Provider, error) {
	q := db.New(pool)
	keys, err := openKeyring(ctx, pool, opts.EncryptionKey)
	if err != nil {
		return nil, err
	}
	tokenKey, err := seal.Key(opts.EncryptionKey, "access tokens")
	if err != nil {
		return nil, err
	}
	store := &storage{pool: pool, q: q, keys: keys}
	options := []op.Option{op.WithCrypto(op.NewAES256GCMCrypto(tokenKey, ""))}
	if config.IsLocal(opts.Issuer) {
		options = append(options, op.WithAllowInsecure())
	}
	p, err := op.NewProvider(&op.Config{
		CodeMethodS256:           true,
		AuthMethodPost:           true,
		GrantTypeRefreshToken:    true,
		DefaultLogoutRedirectURI: signedOutPage,
		// Lets an app connected to several providers tell whose answer it got.
		AuthorizationResponseIssParameterSupported: true,
		BackChannelLogoutSupported:                 true,
		BackChannelLogoutSessionSupported:          true,
	}, store, op.StaticIssuer(opts.Issuer), options...)
	if err != nil {
		return nil, fmt.Errorf("create openid provider: %w", err)
	}
	return &Provider{
		Provider: p, opts: opts, pool: pool, q: q, storage: store, keys: keys,
		signIns: auth.NewRequestLimit(maxSignIns, requestTTL, opts.ClientIPHeader),
		saves:   auth.NewRequestLimit(maxPreferenceSaves, time.Hour, nil),
	}, nil
}

// GrantTypeJWTAuthorizationSupported turns off a grant the library otherwise
// always accepts.
func (p *Provider) GrantTypeJWTAuthorizationSupported() bool { return false }

// Register adds the OpenID endpoints to mux.
func (p *Provider) Register(mux *http.ServeMux) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if len(r.URL.RawQuery) > maxRequest {
				http.Error(w, "the query is too long", http.StatusRequestURITooLong)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
			h(w, r.WithContext(op.ContextWithIssuer(r.Context(), p.opts.Issuer)))
		})
	}
	private := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			h(w, r)
		}
	}
	handle("GET /.well-known/openid-configuration", p.discovery)
	handle("GET /keys", func(w http.ResponseWriter, r *http.Request) { op.Keys(w, r, p.storage) })
	for _, method := range []string{"GET ", "POST "} {
		handle(method+"/authorize", private(p.authorize))
		handle(method+"/userinfo", private(p.userinfo))
		handle(method+"/end_session", private(p.endSession))
	}
	handle("GET "+auth.ContinuePath, private(p.resume))
	handle("POST /oauth/token", private(p.token))
	handle("POST /revoke", private(p.revoke))
	handle("GET /api/preferences", private(p.getPreferences))
	handle("PATCH /api/preferences", private(p.savePreferences))
}

// discovery lists what we serve. The library's own answer also names flows and
// endpoints that are off.
func (p *Provider) discovery(w http.ResponseWriter, r *http.Request) {
	c := op.CreateDiscoveryConfig(r.Context(), p, p.storage)
	c.ScopesSupported = scopes
	c.ClaimsSupported = claims
	c.ResponseTypesSupported = []string{string(oidc.ResponseTypeCode)}
	c.ResponseModesSupported = responseModes
	c.GrantTypesSupported = []oidc.GrantType{oidc.GrantTypeCode, oidc.GrantTypeRefreshToken}
	secret := []oidc.AuthMethod{oidc.AuthMethodBasic, oidc.AuthMethodPost}
	c.TokenEndpointAuthMethodsSupported = secret
	c.RevocationEndpointAuthMethodsSupported = secret
	c.RevocationEndpointAuthSigningAlgValuesSupported = nil
	c.IntrospectionEndpoint = ""
	c.IntrospectionEndpointAuthMethodsSupported = nil
	c.IntrospectionEndpointAuthSigningAlgValuesSupported = nil
	c.DeviceAuthorizationEndpoint = ""
	op.Discover(w, c)
}

// embedded reports whether a page loads this without showing it, as an image
// for example. Any site could use up a network's sign-ins that way. Apps on our
// own domain can still sign in silently in a frame.
func embedded(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "", "document":
		return false
	case "iframe":
		return r.Header.Get("Sec-Fetch-Site") == "cross-site"
	}
	return true
}

func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	if embedded(r) {
		http.Error(w, "open this page to sign in", http.StatusBadRequest)
		return
	}
	allowed := p.signIns.Allow(r)
	if !allowed {
		// Someone else on their network could have used it up.
		sess, ok, err := p.opts.Cookies.RequestSession(r.Context(), p.q, r.Header)
		allowed = err == nil && ok && p.signIns.AllowKey("user "+sess.User.ID.String())
	}
	if !allowed {
		http.Error(w, "too many sign-ins from your network; try again in a few minutes", http.StatusTooManyRequests)
		return
	}
	page := errorPage
	op.Authorize(withErrorPage(w, r, &page), r, validator{p, &page})
}

// validator has the error page say so when it's the app that isn't set up
// right, since an admin can fix that.
type validator struct {
	*Provider
	page *string
}

var _ op.AuthorizeValidator = validator{}

func (v validator) ValidateAuthRequest(ctx context.Context, req *oidc.AuthRequest, store op.Storage, hints *op.IDTokenHintVerifier) (string, error) {
	hint, err := v.Provider.ValidateAuthRequest(ctx, req, store, hints)
	var e *oidc.Error
	if errors.As(err, &e) && e.IsRedirectDisabled() && !errors.Is(err, oidc.ErrServerError()) {
		*v.page = errorPage + "?reason=app"
	}
	return hint, err
}

// ValidateAuthRequest adds our rules to the library's. Until the redirect URI
// has been checked, errors must not redirect.
func (p *Provider) ValidateAuthRequest(ctx context.Context, req *oidc.AuthRequest, store op.Storage, hints *op.IDTokenHintVerifier) (string, error) {
	c, err := store.GetClientByClientID(ctx, req.ClientID)
	if err != nil {
		return "", oidc.ErrInvalidRequestRedirectURI().WithDescription("unknown client_id").WithParent(err)
	}
	app, ok := c.(client)
	if !ok {
		return "", oidc.ErrInvalidRequestRedirectURI().WithDescription("unknown client_id")
	}
	hint, err := op.ValidateAuthRequestClient(ctx, req, app, hints)
	if err != nil {
		return "", err
	}
	switch {
	case req.IDTokenHint != "" && !issuedTo(req.IDTokenHint, req.ClientID):
		return "", oidc.ErrLoginRequired().WithDescription("the id_token_hint isn't an ID token of this app")
	case !slices.Contains(req.Scopes, oidc.ScopeOpenID):
		return "", oidc.ErrInvalidScope().WithDescription("the openid scope is required")
	case req.CodeChallenge == "" && app.App.RequirePkce:
		return "", oidc.ErrInvalidRequest().WithDescription("PKCE is required: send a code_challenge")
	case req.CodeChallenge != "" && req.CodeChallengeMethod != oidc.CodeChallengeMethodS256:
		return "", oidc.ErrInvalidRequest().WithDescription("code_challenge_method must be S256")
	case req.ResponseMode != "" && !slices.Contains(responseModes, string(req.ResponseMode)):
		// Left in place, the bad mode would be how the error is sent.
		req.ResponseMode = ""
		return "", oidc.ErrInvalidRequest().WithDescription("unknown response_mode")
	case max(len(req.State), len(req.Nonce)) > maxOpaque || len(req.CodeChallenge) > maxChallenge:
		return "", oidc.ErrInvalidRequest().WithDescription("state, nonce, or code_challenge is too long")
	}
	return hint, nil
}

// resume sends someone back to the app once they're signed in, or to the
// sign-in page, which returns here. Finishing the request and handing over its
// code happen in one step, so a finished request can't be picked up from
// another browser.
func (p *Provider) resume(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	fail := func(doing string, err error) {
		slog.ErrorContext(ctx, "continue sign-in", "doing", doing, "err", err)
		http.Redirect(w, r, errorPage, http.StatusSeeOther)
	}
	expired := func() { http.Redirect(w, r, errorPage+"?reason=expired", http.StatusSeeOther) }

	id, err := uuid.Parse(r.URL.Query().Get("request"))
	if err != nil {
		expired()
		return
	}
	row, err := p.q.GetOpenAuthRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		expired()
		return
	}
	if err != nil {
		fail("load request", err)
		return
	}
	req := authRequest{row: row}
	sess, signedIn, err := p.opts.Cookies.RequestSession(ctx, p.q, r.Header)
	if err != nil {
		fail("load session", err)
		return
	}
	refuse := func(e *oidc.Error) {
		if err := p.q.DeleteAuthRequest(ctx, id); err != nil {
			fail("delete request", err)
			return
		}
		op.AuthRequestError(withErrorPage(w, r, nil), r, req, e, p)
	}

	rightPerson := !row.UserHint.Valid || sess.User.ID == uuid.UUID(row.UserHint.Bytes)
	recent := !row.SignedInAfter.Valid || !sess.SignedInAt.Before(row.SignedInAfter.Time)
	verified := sess.User.EmailVerifiedAt.Valid || !p.opts.RequireVerifiedEmail()
	next := url.Values{"next": {continueURL(id.String())}}
	switch {
	case signedIn && rightPerson && recent && verified:
		access, err := p.q.GetAccess(ctx, db.GetAccessParams{AppID: row.AppID, UserID: sess.User.ID})
		if err != nil {
			fail("check access", err)
			return
		}
		if !access.Allowed {
			if row.Silent {
				refuse(oidc.ErrAccessDenied().WithDescription("this account can't use the app"))
				return
			}
			// The request stays open in case they have another account.
			http.Redirect(w, r, noAccessPage+"?"+next.Encode(), http.StatusSeeOther)
			return
		}
		done, err := p.finish(ctx, req, sess)
		if errors.Is(err, pgx.ErrNoRows) {
			expired()
			return
		}
		if err != nil {
			fail("finish request", err)
			return
		}
		op.AuthResponse(done, p, withErrorPage(w, r, nil), r)
	case row.Silent && signedIn && rightPerson && recent:
		refuse(oidc.ErrInteractionRequired().WithDescription("the account has to verify its email"))
	case row.Silent:
		refuse(oidc.ErrLoginRequired().WithDescription("nobody is signed in, or not recently enough"))
	case signedIn && !rightPerson && sess.SignedInAt.After(row.CreatedAt.Time):
		// Asking again would only go around in circles.
		refuse(oidc.ErrLoginRequired().WithDescription("someone else signed in"))
	case signedIn && rightPerson && recent:
		http.Redirect(w, r, verifyPage+"?"+next.Encode(), http.StatusSeeOther)
	default:
		if row.LoginHint != "" {
			next.Set("login", row.LoginHint)
		}
		if signedIn {
			next.Set("again", "1")
		}
		http.Redirect(w, r, loginPage+"?"+next.Encode(), http.StatusSeeOther)
	}
}

// finish records that sess signed in to the app. It returns pgx.ErrNoRows if
// the request or the session ended in the meantime, or if the person signed in
// again: sess may be from a copy of the cookie they had before.
func (p *Provider) finish(ctx context.Context, req authRequest, sess auth.Session) (authRequest, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return authRequest{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := p.q.WithTx(tx)
	in, err := q.CreateAppSession(ctx, db.CreateAppSessionParams{AppID: req.row.AppID, Scopes: req.row.Scopes, SessionID: sess.ID, SignedInAt: pgtype.Timestamptz{Time: sess.SignedInAt, Valid: true}})
	if err != nil {
		return authRequest{}, fmt.Errorf("create app session: %w", err)
	}
	if err := q.DeleteExtraAppSessions(ctx, db.DeleteExtraAppSessionsParams{SessionID: sess.ID, AppID: req.row.AppID, Keep: maxAppSignIns}); err != nil {
		return authRequest{}, fmt.Errorf("delete old app sessions: %w", err)
	}
	n, err := q.FinishAuthRequest(ctx, db.FinishAuthRequestParams{ID: req.row.ID, AppSessionID: in.ID})
	if err != nil {
		return authRequest{}, fmt.Errorf("finish request: %w", err)
	}
	if n == 0 {
		return authRequest{}, pgx.ErrNoRows
	}
	if err := tx.Commit(ctx); err != nil {
		return authRequest{}, fmt.Errorf("commit: %w", err)
	}
	req.signIn = signIn{
		id:        in.ID,
		sessionID: in.SessionID,
		appID:     in.AppID,
		userID:    sess.User.ID,
		scopes:    in.Scopes,
		at:        in.SignedInAt.Time,
		method:    in.Method,
	}
	return req, nil
}

// tokenCall is a request for tokens, which storage reaches through its context.
type tokenCall struct {
	// appID is the app that proved who it is. Only codes need it.
	appID uuid.UUID
	// fault is an error of ours that the library would report as the app's.
	fault error
	// busy is whether the app refreshed too often.
	busy bool
}

type tokenCallKey struct{}

func tokenCallFrom(ctx context.Context) *tokenCall {
	if c, ok := ctx.Value(tokenCallKey{}).(*tokenCall); ok {
		return c
	}
	return &tokenCall{}
}

func (c *tokenCall) fail(err error) error {
	if !errors.Is(err, pgx.ErrNoRows) {
		c.fault = err
	}
	return err
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	call := &tokenCall{}
	r = r.WithContext(context.WithValue(r.Context(), tokenCallKey{}, call))
	// The library uses a code up before it checks who sent it, which would let
	// anyone who saw one end the sign-in.
	if r.FormValue("grant_type") == string(oidc.GrantTypeCode) {
		req, err := op.ParseAccessTokenRequest(r, p.Decoder())
		if err == nil {
			err = op.AuthorizeClientIDSecret(r.Context(), req.ClientID, req.ClientSecret, p.storage)
		}
		if err == nil {
			call.appID, err = uuid.Parse(req.ClientID)
		}
		if err != nil {
			op.RequestError(w, r, err, nil)
			return
		}
	}
	// Told that a good token is bad, an app would throw it away.
	op.Exchange(&errorReplacer{ResponseWriter: w, replace: func(w http.ResponseWriter) bool {
		if call.busy {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":"temporarily_unavailable","error_description":"refreshed too often; use the access token until it expires"}`)
			return true
		}
		if call.fault == nil {
			return false
		}
		op.RequestError(w, r, oidc.ErrServerError().WithParent(call.fault), nil)
		return true
	}}, r, p)
}

func (p *Provider) revoke(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		op.RequestError(w, r, oidc.ErrInvalidRequest().WithParent(err), nil)
		return
	}
	// The library takes a wrong hint to mean the token doesn't exist.
	r.Form.Del("token_type_hint")
	op.Revoke(w, r, p)
}

// tokenUser returns who the access token in a request is for. It returns false
// once it has answered the request, because the token is bad or it can't tell.
func (p *Provider) tokenUser(w http.ResponseWriter, r *http.Request) (db.GetAccessTokenUserRow, bool) {
	refuse := func() (db.GetAccessTokenUserRow, bool) {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		http.Error(w, "invalid access token", http.StatusUnauthorized)
		return db.GetAccessTokenUserRow{}, false
	}
	token, err := op.ParseUserinfoRequest(r, p.Decoder())
	if err != nil || token == "" {
		return refuse()
	}
	plain, err := p.Crypto().Decrypt(token)
	if err != nil {
		return refuse()
	}
	rawID, _, _ := strings.Cut(plain, ":")
	id, err := uuid.Parse(rawID)
	if err != nil {
		return refuse()
	}
	row, err := p.q.GetAccessTokenUser(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return refuse()
	}
	if err != nil {
		failLoading(w, r, err)
		return row, false
	}
	return row, true
}

func failLoading(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "load an account for an app", "err", err)
	http.Error(w, "could not load the account", http.StatusInternalServerError)
}

// userinfo replaces the library's handler, which answers 403 whether the token
// is bad or the database is down. Apps have to tell those apart.
func (p *Provider) userinfo(w http.ResponseWriter, r *http.Request) {
	row, ok := p.tokenUser(w, r)
	if !ok {
		return
	}
	preferences, err := preference.Values(r.Context(), p.q, row.AppID, row.User.ID)
	if err != nil {
		failLoading(w, r, err)
		return
	}
	info := &oidc.UserInfo{Subject: row.User.ID.String()}
	info.AppendClaims("roles", row.Roles)
	info.AppendClaims("preferences", preferences)
	if slices.Contains(row.Scopes, oidc.ScopeProfile) {
		info.Name = row.User.Name
		info.PreferredUsername = row.User.Username
		attributes, err := p.q.ListSharedAttributes(r.Context(), row.User.ID)
		if err != nil {
			failLoading(w, r, err)
			return
		}
		claim := make(map[string]json.RawMessage, len(attributes))
		for _, a := range attributes {
			claim[a.Key] = a.Value
		}
		info.AppendClaims("attributes", claim)
	}
	if slices.Contains(row.Scopes, oidc.ScopeEmail) {
		info.Email = row.User.Email
		info.EmailVerified = oidc.Bool(row.User.EmailVerifiedAt.Valid)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

// endSession signs someone out for an app. The app proves they came from it
// with an ID token from the session this browser has. Without that, any site
// could sign people out with a link, so they're asked first.
func (p *Provider) endSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.Method == http.MethodPost {
		// Browsers leave our cookie off a form posted by another site, but not
		// off the page it redirects to.
		if err := r.ParseForm(); err != nil {
			http.Error(w, "could not read the form", http.StatusBadRequest)
			return
		}
		//nolint:gosec // only the query can be changed, and it's encoded
		http.Redirect(w, r, "/end_session?"+r.Form.Encode(), http.StatusSeeOther)
		return
	}
	fail := func(err error) {
		slog.WarnContext(ctx, "end session", "err", err)
		http.Redirect(w, r, errorPage+"?reason=sign-out", http.StatusSeeOther)
	}
	parsed, err := op.ParseEndSessionRequest(r, p.Decoder())
	if err != nil {
		fail(err)
		return
	}
	if parsed.IdTokenHint != "" {
		// A token we can't check proves nothing. That can be an honest one, if its
		// key has been replaced since.
		_, err := op.VerifyIDTokenHint[*oidc.IDTokenClaims](ctx, parsed.IdTokenHint, p.IDTokenHintVerifier(ctx))
		if errors.As(err, &op.IDTokenHintExpiredError{}) {
			err = nil
		}
		if err == nil {
			_, err = idToken(parsed.IdTokenHint)
		}
		if err != nil {
			slog.WarnContext(ctx, "end session: ignored the ID token", "err", err)
			parsed.IdTokenHint = ""
		}
	}
	req, err := op.ValidateEndSessionRequest(ctx, parsed, p)
	if err != nil {
		fail(err)
		return
	}
	sess, signedIn, err := p.opts.Cookies.RequestSession(ctx, p.q, r.Header)
	if err != nil {
		fail(err)
		return
	}
	switch {
	case signedIn && (req.IDTokenHintClaims == nil || req.IDTokenHintClaims.SessionID != sess.ID.String()):
		http.Redirect(w, r, signOutPage, http.StatusSeeOther)
		return
	case signedIn:
		if err := p.q.DeleteSession(ctx, sess.ID); err != nil {
			fail(err)
			return
		}
		http.SetCookie(w, p.opts.Cookies.Clear(ctx))
	case req.IDTokenHintClaims != nil:
		// This could be a copy of the token in someone else's hands, so it only
		// ends the app's own part of the session.
		if err := p.endAppSignIn(ctx, req); err != nil {
			fail(err)
			return
		}
	}
	//nolint:gosec // checked against the registered addresses
	http.Redirect(w, r, req.RedirectURI, http.StatusSeeOther)
}

// idToken reads a hint whose signature the library checked. It takes anything we
// signed, and logout tokens can end up in an app's logs.
func idToken(raw string) (*oidc.IDTokenClaims, error) {
	claims := &oidc.IDTokenClaims{}
	if _, err := oidc.ParseToken(raw, claims); err != nil {
		return nil, fmt.Errorf("read token: %w", err)
	}
	if claims.Claims["events"] != nil {
		return nil, errors.New("it's a logout token")
	}
	return claims, nil
}

func issuedTo(raw, clientID string) bool {
	claims, err := idToken(raw)
	return err == nil && slices.Contains(claims.Audience, clientID)
}

func (p *Provider) endAppSignIn(ctx context.Context, req *op.EndSessionRequest) error {
	sid, err := uuid.Parse(req.IDTokenHintClaims.SessionID)
	if err != nil {
		return fmt.Errorf("read sid: %w", err)
	}
	appID, err := uuid.Parse(req.ClientID)
	if err != nil {
		return fmt.Errorf("read client_id: %w", err)
	}
	if err := p.q.DeleteAppSessions(ctx, db.DeleteAppSessionsParams{SessionID: sid, AppID: appID}); err != nil {
		return fmt.Errorf("end app sign-in: %w", err)
	}
	return nil
}

// withErrorPage shows our error page in place of the library's plain text. Why
// it failed goes to the log, since the person can't do anything about it. page
// can be changed until then, and is errorPage if nil.
func withErrorPage(w http.ResponseWriter, r *http.Request, page *string) http.ResponseWriter {
	return &errorReplacer{ResponseWriter: w, replace: func(w http.ResponseWriter) bool {
		to := errorPage
		if page != nil {
			to = *page
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return true
	}}
}

// errorReplacer gives replace the chance to answer instead of an error.
type errorReplacer struct {
	http.ResponseWriter
	replace  func(http.ResponseWriter) bool
	replaced bool
}

func (w *errorReplacer) WriteHeader(status int) {
	if status >= http.StatusBadRequest && w.replace(w.ResponseWriter) {
		w.replaced = true
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *errorReplacer) Write(b []byte) (int, error) {
	if w.replaced {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}
