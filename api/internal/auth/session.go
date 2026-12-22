package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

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

type Session struct {
	User      db.User
	TokenHash []byte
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

// LookupSessions finds the user for a session token hash, and marks the
// session seen from the caller's address every few minutes.
func LookupSessions(q *db.Queries) SessionLookup {
	return func(ctx context.Context, tokenHash []byte) (db.User, error) {
		return q.LookupSession(ctx, db.LookupSessionParams{TokenHash: tokenHash, Ip: ClientIP(ctx)})
	}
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

func (c Cookies) StartSession(ctx context.Context, q *db.Queries, userID uuid.UUID) (*http.Cookie, error) {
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
	if err := q.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: hashToken(token),
		UserID:    userID,
		ExpiresAt: timestamptz(expires),
		Ip:        ClientIP(ctx),
		UserAgent: strings.ToValidUTF8(ua, ""),
	}); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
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
