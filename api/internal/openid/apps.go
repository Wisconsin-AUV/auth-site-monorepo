package openid

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	kindSignIn  = "sign_in"
	kindSignOut = "sign_out"
)

// NewApp describes an app to connect.
type NewApp struct {
	Name string
	// SignInURIs and SignOutURIs are where the app may have people sent back to.
	SignInURIs  []string
	SignOutURIs []string
	RequirePKCE bool
}

// CreateApp adds an app and returns it with its secret, which is only kept as
// a hash.
func CreateApp(ctx context.Context, pool *pgxpool.Pool, n NewApp) (db.App, string, error) {
	n.Name = strings.TrimSpace(n.Name)
	if n.Name == "" || len(n.Name) > 100 {
		return db.App{}, "", errors.New("name must be 1 to 100 characters")
	}
	if len(n.SignInURIs) == 0 {
		return db.App{}, "", errors.New("an app needs at least one redirect URI")
	}
	uris := map[string][]string{kindSignIn: n.SignInURIs, kindSignOut: n.SignOutURIs}
	for _, list := range uris {
		for _, uri := range list {
			if err := checkRedirectURI(uri); err != nil {
				return db.App{}, "", err
			}
		}
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return db.App{}, "", fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	a, err := q.CreateApp(ctx, db.CreateAppParams{Name: n.Name, RequirePkce: n.RequirePKCE})
	if err != nil {
		return db.App{}, "", fmt.Errorf("create app: %w", err)
	}
	for kind, list := range uris {
		for _, uri := range list {
			if err := q.AddAppRedirectURI(ctx, db.AddAppRedirectURIParams{AppID: a.ID, Kind: kind, Uri: uri}); err != nil {
				return db.App{}, "", fmt.Errorf("add redirect uri: %w", err)
			}
		}
	}
	secret := newToken()
	if err := q.AddAppSecret(ctx, db.AddAppSecretParams{AppID: a.ID, SecretHash: hashToken(secret)}); err != nil {
		return db.App{}, "", fmt.Errorf("add secret: %w", err)
	}
	err = audit.Record(ctx, q, audit.Entry{
		Action:     audit.AppCreate,
		TargetType: audit.TargetApp,
		TargetID:   a.ID.String(),
		TargetName: a.Name,
		Details: map[string]any{
			"redirect_uris": n.SignInURIs,
			"sign_out_uris": n.SignOutURIs,
			"pkce":          n.RequirePKCE,
		},
	})
	if err != nil {
		return db.App{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.App{}, "", fmt.Errorf("commit: %w", err)
	}
	return a, secret, nil
}

// checkRedirectURI keeps codes from being sent anywhere they could be read on
// the way. Plain HTTP is fine on localhost, where they never leave the machine.
func checkRedirectURI(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || u.User != nil:
		return fmt.Errorf("%q is not a full address like https://krill.example.com/callback", raw)
	case u.Scheme != "https" && (u.Scheme != "http" || !config.IsLocal(raw)):
		return fmt.Errorf("%q must be HTTPS except on localhost", raw)
	case strings.ContainsAny(raw, "*#"):
		return fmt.Errorf("%q can't have a wildcard or a fragment", raw)
	}
	return nil
}

func newToken() string {
	raw := make([]byte, 32)
	// Never fails: Go ends the program if the system has no randomness.
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// client is a connected app as the OpenID library sees it.
type client struct {
	db.GetAppRow
}

var _ op.Client = client{}

func (c client) GetID() string                       { return c.App.ID.String() }
func (c client) RedirectURIs() []string              { return c.SignInUris }
func (c client) PostLogoutRedirectURIs() []string    { return c.SignOutUris }
func (c client) ApplicationType() op.ApplicationType { return op.ApplicationTypeWeb }

// AuthMethod also lets an app send its secret in the request body.
func (c client) AuthMethod() oidc.AuthMethod { return oidc.AuthMethodBasic }

func (c client) ResponseTypes() []oidc.ResponseType {
	return []oidc.ResponseType{oidc.ResponseTypeCode}
}

func (c client) GrantTypes() []oidc.GrantType {
	return []oidc.GrantType{oidc.GrantTypeCode, oidc.GrantTypeRefreshToken}
}

func (c client) LoginURL(requestID string) string    { return continueURL(requestID) }
func (c client) AccessTokenType() op.AccessTokenType { return op.AccessTokenTypeBearer }
func (c client) IDTokenLifetime() time.Duration      { return idTokenTTL }
func (c client) DevMode() bool                       { return false }
func (c client) IsScopeAllowed(string) bool          { return false }
func (c client) ClockSkew() time.Duration            { return 0 }

// IDTokenUserinfoClaimsAssertion is off, so names and emails come from
// /userinfo, as the spec has it for apps that can call it.
func (c client) IDTokenUserinfoClaimsAssertion() bool { return false }

// RestrictAdditionalIdTokenScopes keeps our claims in the ID token when an app
// refreshes with fewer scopes. The library leaves them out if none remain.
func (c client) RestrictAdditionalIdTokenScopes() func([]string) []string {
	return func([]string) []string { return []string{oidc.ScopeOpenID} }
}

func (c client) RestrictAdditionalAccessTokenScopes() func([]string) []string {
	return func(scopes []string) []string { return scopes }
}

func continueURL(requestID string) string {
	return auth.ContinuePath + "?request=" + url.QueryEscape(requestID)
}
