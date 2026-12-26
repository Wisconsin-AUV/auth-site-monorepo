package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	sessionTTL = 30 * 24 * time.Hour
	// LastLoginCookie names the sign-in method last used on this browser, so
	// the login page can point it out.
	LastLoginCookie = "auth_last_login"
	lastLoginTTL    = 365 * 24 * time.Hour
	// PasskeyOfferedCookie is set by the sign-in pages once this browser doesn't
	// need to be offered a passkey.
	PasskeyOfferedCookie = "auth_passkey_offered" //nolint:gosec // the name of a cookie
)

// How someone signed in. The web app reads these from LastLoginCookie.
const (
	MethodPassword = "password"
	MethodCode     = "code"
	MethodSlack    = "slack"
	MethodPasskey  = "passkey"
)

type Session struct {
	ID   uuid.UUID
	User db.User
	// Admin is only ever set on the account site.
	Admin bool
	// SignedInAt is when they last proved who they are, not when the session
	// was last used.
	SignedInAt time.Time
	// ConfirmedAt is when they last typed their password on the account site,
	// or zero.
	ConfirmedAt time.Time
	Method      string
	// idHash is what the account site stores this browser under.
	idHash []byte
}

type sessionKey struct{}

func withSession(ctx context.Context, s Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

// WithUser runs a call as the user, just signed in, for tests that call
// services directly.
func WithUser(ctx context.Context, u db.User) context.Context {
	return withSession(ctx, Session{User: u, SignedInAt: time.Now()})
}

// WithSession runs a call in a session, and WithClientIP from an address, for
// tests that call services directly.
func WithSession(ctx context.Context, s Session) context.Context {
	return withSession(ctx, s)
}

func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

// SessionFrom returns the caller's session. It is always set for procedures
// that need one.
func SessionFrom(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(sessionKey{}).(Session)
	return s, ok
}

// CallerID is the ID of the signed-in user, or the zero UUID on a public
// procedure.
func CallerID(ctx context.Context) uuid.UUID {
	s, _ := SessionFrom(ctx)
	return s.User.ID
}

type clientIPKey struct{}

// ClientIP is the caller's address, or empty outside an RPC.
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	return ip
}

type userAgentKey struct{}

func userAgent(ctx context.Context) string {
	ua, _ := ctx.Value(userAgentKey{}).(string)
	return ua
}

// withClient records who is calling, for the sessions they start.
func withClient(ctx context.Context, ip, ua string) context.Context {
	ctx = context.WithValue(ctx, clientIPKey{}, ip)
	return context.WithValue(ctx, userAgentKey{}, ua)
}

// maxSessions is how many an account can have. Past that, signing in ends the
// one used longest ago.
const maxSessions = 50

// maxIDSessions is how many sign-ins to the account site a session keeps. A
// browser only needs one.
const maxIDSessions = 10

// maxUserAgent keeps a client from storing an arbitrarily long header.
const maxUserAgent = 512

func storedUserAgent(ctx context.Context) string {
	ua := userAgent(ctx)
	if len(ua) > maxUserAgent {
		ua = ua[:maxUserAgent]
	}
	return strings.ToValidUTF8(ua, "")
}

// LookupSessions finds the session for a token hash on the site being asked,
// and marks it seen from the caller's address every few minutes.
func LookupSessions(q *db.Queries) SessionLookup {
	return func(ctx context.Context, tokenHash []byte) (Session, error) {
		if siteFrom(ctx) == AccountSite {
			row, err := q.LookupIDSession(ctx, db.LookupIDSessionParams{TokenHash: tokenHash, Ip: ClientIP(ctx)})
			if err != nil {
				return Session{}, err
			}
			return Session{
				ID:          row.ID,
				User:        row.User,
				Admin:       row.Admin,
				SignedInAt:  row.SignedInAt.Time,
				ConfirmedAt: row.ConfirmedAt.Time,
				Method:      row.Method,
				idHash:      tokenHash,
			}, nil
		}
		row, err := q.LookupSession(ctx, db.LookupSessionParams{TokenHash: tokenHash, Ip: ClientIP(ctx)})
		if err != nil {
			return Session{}, err
		}
		return Session{
			ID:         row.ID,
			User:       row.User,
			SignedInAt: row.SignedInAt.Time,
			Method:     row.Method,
		}, nil
	}
}

// RequestSession is the session of a browser request that isn't an RPC, which
// the interceptor doesn't see. ok is false when nobody is signed in.
func (c Cookies) RequestSession(ctx context.Context, q *db.Queries, h http.Header) (s Session, ok bool, err error) {
	token := c.token(ctx, h)
	if token == "" {
		return Session{}, false, nil
	}
	s, err = LookupSessions(q)(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, fmt.Errorf("load session: %w", err)
	}
	return s, true, nil
}

// RequestContext has what StartSession needs from a browser request that isn't
// an RPC: who is calling, and the session a new one replaces.
func (c Cookies) RequestContext(r *http.Request, q *db.Queries, ipHeader string) (context.Context, error) {
	ctx := withClient(r.Context(), clientIP(r.RemoteAddr, r.Header, ipHeader), r.UserAgent())
	s, ok, err := c.RequestSession(ctx, q, r.Header)
	if ok {
		ctx = withSession(ctx, s)
	}
	return ctx, err
}

// DescribeDevice names the browser and OS in a User-Agent, such as "Firefox
// on macOS".
func DescribeDevice(ua string) string {
	return describeDevice(ua)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

type Cookies struct {
	// Secure is set when the app is served over HTTPS.
	Secure bool
}

// Name is what a cookie is called in the browser, which only lets the host it
// is for set one with this prefix. Otherwise any of the team's subdomains
// could plant one. It needs HTTPS, so local instances go without.
func (c Cookies) Name(name string) string {
	if c.Secure {
		return "__Host-" + name
	}
	return name
}

func (c Cookies) sessionName(site Site) string {
	if site == AccountSite {
		return c.Name("id_session")
	}
	return c.Name("auth_session")
}

func (c Cookies) token(ctx context.Context, h http.Header) string {
	cookie, err := (&http.Request{Header: h}).Cookie(c.sessionName(siteFrom(ctx)))
	if err != nil {
		return ""
	}
	return cookie.Value
}

// newSessionToken returns a token for a session cookie, which is stored as its
// hash.
func newSessionToken() string {
	raw := make([]byte, 32)
	// Never fails: Go ends the program if the system has no randomness.
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// StartSession signs the user in on the caller's browser. Someone signing in
// again keeps their session under a new token, and anyone else's session on
// that browser ends.
func (c Cookies) StartSession(ctx context.Context, q *db.Queries, userID uuid.UUID, method string) (*http.Cookie, error) {
	token := newSessionToken()
	expires := time.Now().Add(sessionTTL)
	if err := q.DeleteExpiredSessions(ctx); err != nil {
		return nil, fmt.Errorf("delete expired sessions: %w", err)
	}
	ua := storedUserAgent(ctx)
	var renewed int64
	if old, ok := SessionFrom(ctx); ok {
		var err error
		if old.User.ID == userID {
			renewed, err = q.RenewSession(ctx, db.RenewSessionParams{
				ID:        old.ID,
				TokenHash: hashToken(token),
				UserID:    userID,
				ExpiresAt: timestamptz(expires),
				Ip:        ClientIP(ctx),
				UserAgent: ua,
				Method:    method,
			})
		} else {
			err = q.DeleteSession(ctx, old.ID)
		}
		if err != nil {
			return nil, fmt.Errorf("replace session: %w", err)
		}
	}
	if renewed == 0 {
		if err := q.CreateSession(ctx, db.CreateSessionParams{
			TokenHash: hashToken(token),
			UserID:    userID,
			ExpiresAt: timestamptz(expires),
			Ip:        ClientIP(ctx),
			UserAgent: ua,
			Method:    method,
		}); err != nil {
			return nil, fmt.Errorf("create session: %w", err)
		}
	}
	if err := q.DeleteExtraSessions(ctx, db.DeleteExtraSessionsParams{UserID: userID, Keep: maxSessions}); err != nil {
		return nil, fmt.Errorf("delete extra sessions: %w", err)
	}
	if err := q.TouchLogin(ctx, userID); err != nil {
		return nil, fmt.Errorf("record login: %w", err)
	}
	return c.session(SignInSite, token, expires), nil
}

// StartAccountSession signs the browser in to the account site, as part of the
// session it has on the sign-in site. It returns pgx.ErrNoRows if that one has
// ended, or if signedInAt isn't its last sign-in: someone could have started
// this with a copy of the cookie from before. h has the browser's cookies.
func (c Cookies) StartAccountSession(ctx context.Context, q *db.Queries, sessionID, userID uuid.UUID, signedInAt time.Time, h http.Header) (*http.Cookie, error) {
	token := newSessionToken()
	n, err := q.CreateIDSession(ctx, db.CreateIDSessionParams{TokenHash: hashToken(token), SessionID: sessionID, UserID: userID, SignedInAt: timestamptz(signedInAt)})
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	if n == 0 {
		return nil, pgx.ErrNoRows
	}
	if err := q.DeleteExtraIDSessions(ctx, db.DeleteExtraIDSessionsParams{SessionID: sessionID, Keep: maxIDSessions}); err != nil {
		return nil, fmt.Errorf("delete extra sessions: %w", err)
	}
	if old := c.token(WithSite(ctx, AccountSite), h); old != "" {
		if err := q.DeleteIDSession(ctx, hashToken(old)); err != nil {
			return nil, fmt.Errorf("delete old session: %w", err)
		}
	}
	return c.session(AccountSite, token, time.Now().Add(sessionTTL)), nil
}

// replaceSessions ends every session s's owner has, and gives the caller's
// browser a new one on the account site. Someone could have a copy of any
// cookie from before, including the caller's. That also signs the caller out
// of the sign-in site and their apps.
func (c Cookies) replaceSessions(ctx context.Context, q *db.Queries, s Session) (*http.Cookie, error) {
	// Nobody has the token this hash is of.
	copied, err := q.CopySession(ctx, db.CopySessionParams{ID: s.ID, TokenHash: hashToken(newSessionToken())})
	if err != nil {
		return nil, fmt.Errorf("copy session: %w", err)
	}
	if err := q.DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{UserID: s.User.ID, ID: copied.ID}); err != nil {
		return nil, fmt.Errorf("delete sessions: %w", err)
	}
	return c.StartAccountSession(ctx, q, copied.ID, s.User.ID, copied.SignedInAt.Time, http.Header{})
}

func (c Cookies) LastLogin(method string) *http.Cookie {
	//nolint:gosec // the login page reads it, and it only names a sign-in method
	return &http.Cookie{
		Name:     LastLoginCookie,
		Value:    method,
		Path:     "/",
		Expires:  time.Now().Add(lastLoginTTL),
		Secure:   c.Secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// Clear signs the browser out of the site being asked.
func (c Cookies) Clear(ctx context.Context) *http.Cookie {
	return c.session(siteFrom(ctx), "", time.Unix(0, 0))
}

func (c Cookies) session(site Site, value string, expires time.Time) *http.Cookie {
	//nolint:gosec // Secure is off only when the app is served over plain HTTP
	return &http.Cookie{
		Name:     c.sessionName(site),
		Value:    value,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   c.Secure,
		// Lax, not Strict, so people are still signed in when an app sends them
		// here.
		SameSite: http.SameSiteLaxMode,
	}
}
