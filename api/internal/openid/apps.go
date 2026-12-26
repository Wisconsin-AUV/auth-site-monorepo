package openid

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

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
