package openid

import (
	"time"

	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

// signIn is one person's sign-in to one app, which tokens are made from.
type signIn struct {
	// id is the app session, which every token from the sign-in belongs to.
	id        uuid.UUID
	sessionID uuid.UUID
	appID     uuid.UUID
	userID    uuid.UUID
	scopes    []string
	at        time.Time
	method    string
	roles     []string
}

func (s signIn) GetSubject() string     { return s.userID.String() }
func (s signIn) GetClientID() string    { return s.appID.String() }
func (s signIn) GetAudience() []string  { return []string{s.appID.String()} }
func (s signIn) GetScopes() []string    { return s.scopes }
func (s signIn) GetAuthTime() time.Time { return s.at }
func (s signIn) details() signIn        { return s }

// GetAMR uses the names in RFC 8176, which has none for signing in elsewhere.
func (s signIn) GetAMR() []string {
	switch s.method {
	case auth.MethodPassword:
		return []string{"pwd"}
	case auth.MethodCode:
		return []string{"otp"}
	case auth.MethodPasskey:
		// Every one is unlocked with a PIN, a password, or a fingerprint or face.
		return []string{"pop", "mfa"}
	}
	return nil
}

// authRequest is a sign-in an app asked for. signIn is empty until the person
// has signed in.
type authRequest struct {
	signIn
	row db.AuthRequest
}

var _ op.AuthRequest = authRequest{}

func (a authRequest) GetID() string                      { return a.row.ID.String() }
func (a authRequest) GetACR() string                     { return "" }
func (a authRequest) GetClientID() string                { return a.row.AppID.String() }
func (a authRequest) GetNonce() string                   { return a.row.Nonce }
func (a authRequest) GetRedirectURI() string             { return a.row.RedirectUri }
func (a authRequest) GetResponseType() oidc.ResponseType { return oidc.ResponseTypeCode }
func (a authRequest) GetResponseMode() oidc.ResponseMode {
	return oidc.ResponseMode(a.row.ResponseMode)
}
func (a authRequest) GetState() string { return a.row.State }
func (a authRequest) Done() bool       { return a.id != uuid.Nil }

func (a authRequest) GetCodeChallenge() *oidc.CodeChallenge {
	if a.row.CodeChallenge == "" {
		return nil
	}
	return &oidc.CodeChallenge{Challenge: a.row.CodeChallenge, Method: oidc.CodeChallengeMethodS256}
}

// refreshRequest is an app trading in a refresh token.
type refreshRequest struct {
	signIn
}

var _ op.RefreshTokenRequest = (*refreshRequest)(nil)

// SetCurrentScopes narrows the new access token. The sign-in keeps its scopes.
func (r *refreshRequest) SetCurrentScopes(scopes []string) { r.scopes = scopes }
