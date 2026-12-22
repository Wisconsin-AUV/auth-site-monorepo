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
	CookieName = "auth_session"
	sessionTTL = 30 * 24 * time.Hour
	// LastLoginCookie names the sign-in method last used on this browser, so
	// the login page can point it out.
	LastLoginCookie = "auth_last_login"
	lastLoginTTL    = 365 * 24 * time.Hour
)

// How someone signed in. The web app reads these from LastLoginCookie.
const (
	MethodPassword = "password"
	MethodCode     = "code"
	MethodSlack    = "slack"
)

type Session struct {
	ID        uuid.UUID
	User      db.User
	TokenHash []byte
	// SignedInAt is when they last proved who they are, not when the session
	// was last used.
	SignedInAt time.Time
	Method     string
}

type sessionKey struct{}

func withSession(ctx context.Context, s Session) context.Context {
	return context.WithValue(ctx, sessionKey{}, s)
}

// WithUser runs a call as the user without a session token, for tests that
// call services directly.
func WithUser(ctx context.Context, u db.User) context.Context {
	return withSession(ctx, Session{User: u})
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

// maxUserAgent keeps a client from storing an arbitrarily long header.
const maxUserAgent = 512

// LookupSessions finds the session for a token hash, and marks it seen from
// the caller's address every few minutes.
func LookupSessions(q *db.Queries) SessionLookup {
	return func(ctx context.Context, tokenHash []byte) (Session, error) {
		row, err := q.LookupSession(ctx, db.LookupSessionParams{TokenHash: tokenHash, Ip: ClientIP(ctx)})
		if err != nil {
			return Session{}, err
		}
		return Session{
			ID:         row.ID,
			User:       row.User,
			TokenHash:  tokenHash,
			SignedInAt: row.SignedInAt.Time,
			Method:     row.Method,
		}, nil
	}
}

// RequestSession is the session of a browser request that isn't an RPC, which
// the interceptor doesn't see. ok is false when nobody is signed in.
func RequestSession(ctx context.Context, q *db.Queries, h http.Header) (s Session, ok bool, err error) {
	token := tokenFromHeader(h)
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

// DescribeDevice names the browser and OS in a User-Agent, such as "Firefox
// on macOS".
func DescribeDevice(ua string) string {
	return describeDevice(ua)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func tokenFromHeader(h http.Header) string {
	c, err := (&http.Request{Header: h}).Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

type Cookies struct {
	// Secure is set when the app is served over HTTPS.
	Secure bool
}

// StartSession signs the user in on the caller's browser. Someone signing in
// again keeps their session under a new token, and anyone else's session on
// that browser ends.
func (c Cookies) StartSession(ctx context.Context, q *db.Queries, userID uuid.UUID, method string) (*http.Cookie, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("read session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := time.Now().Add(sessionTTL)
	if err := q.DeleteExpiredSessions(ctx); err != nil {
		return nil, fmt.Errorf("delete expired sessions: %w", err)
	}
	ua := userAgent(ctx)
	if len(ua) > maxUserAgent {
		ua = ua[:maxUserAgent]
	}
	ua = strings.ToValidUTF8(ua, "")
	var renewed int64
	if old, ok := SessionFrom(ctx); ok {
		var err error
		if old.User.ID == userID {
			renewed, err = q.RenewSession(ctx, db.RenewSessionParams{
				OldTokenHash: old.TokenHash,
				TokenHash:    hashToken(token),
				UserID:       userID,
				ExpiresAt:    timestamptz(expires),
				Ip:           ClientIP(ctx),
				UserAgent:    ua,
				Method:       method,
			})
		} else {
			err = q.DeleteSession(ctx, old.TokenHash)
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
	if err := q.TouchLogin(ctx, userID); err != nil {
		return nil, fmt.Errorf("record login: %w", err)
	}
	return c.cookie(token, expires), nil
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

func (c Cookies) Clear() *http.Cookie {
	return c.cookie("", time.Unix(0, 0))
}

func (c Cookies) cookie(value string, expires time.Time) *http.Cookie {
	//nolint:gosec // Secure is off only when the app is served over plain HTTP
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   c.Secure,
		// Lax keeps the cookie off cross-site POSTs, which covers CSRF for RPCs.
		SameSite: http.SameSiteLaxMode,
	}
}
