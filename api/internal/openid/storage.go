package openid

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	requestTTL     = 10 * time.Minute
	codeTTL        = time.Minute
	accessTokenTTL = 10 * time.Minute
	idTokenTTL     = time.Hour
	// refreshGrace is how long an app that lost our answer can send the same
	// refresh token again.
	refreshGrace = 30 * time.Second
	// maxRefreshes is how many times an app can refresh one sign-in in an hour.
	// Access tokens last long enough to need about six.
	maxRefreshes = 100
	// maxAgeLimit keeps a huge max_age from overflowing a Postgres interval.
	maxAgeLimit = 10 * 365 * 24 * 60 * 60
	maxHint     = 254
)

// storage keeps the OpenID library's state in Postgres.
type storage struct {
	pool *pgxpool.Pool
	q    *db.Queries
	keys *keyring
}

var (
	_ op.Storage                   = (*storage)(nil)
	_ op.CanSetUserinfoFromRequest = (*storage)(nil)
)

// serverError tells the library the fault is ours, so apps retry instead of
// treating it as a refusal.
func serverError(err error, doing string) error {
	return oidc.ErrServerError().WithParent(fmt.Errorf("%s: %w", doing, err))
}

func (s *storage) CreateAuthRequest(ctx context.Context, req *oidc.AuthRequest, userID string) (op.AuthRequest, error) {
	appID, err := uuid.Parse(req.ClientID)
	if err != nil {
		return nil, oidc.ErrInvalidClient().WithParent(err)
	}
	if err := s.q.DeleteOldAuthRequests(ctx); err != nil {
		return nil, serverError(err, "delete old requests")
	}
	params := db.CreateAuthRequestParams{
		AppID:         appID,
		RedirectUri:   req.RedirectURI,
		ResponseMode:  string(req.ResponseMode),
		Scopes:        slices.DeleteFunc(slices.Clone(scopes), func(s string) bool { return !slices.Contains(req.Scopes, s) }),
		State:         req.State,
		Nonce:         req.Nonce,
		CodeChallenge: req.CodeChallenge,
		Silent:        slices.Contains(req.Prompt, oidc.PromptNone),
		TtlSeconds:    requestTTL.Seconds(),
	}
	if len(req.LoginHint) <= maxHint {
		params.LoginHint = req.LoginHint
	}
	if id, err := uuid.Parse(userID); err == nil {
		params.UserHint = pgtype.UUID{Bytes: id, Valid: true}
	}
	switch {
	case slices.Contains(req.Prompt, oidc.PromptSelectAccount):
		params.MaxAge = pgtype.Float8{Valid: true}
	case req.MaxAge != nil:
		params.MaxAge = pgtype.Float8{Float64: float64(min(*req.MaxAge, maxAgeLimit)), Valid: true}
	}
	row, err := s.q.CreateAuthRequest(ctx, params)
	if err != nil {
		return nil, serverError(err, "save request")
	}
	return authRequest{row: row}, nil
}

func (s *storage) SaveAuthCode(ctx context.Context, id, code string) error {
	requestID, err := uuid.Parse(id)
	if err != nil {
		return serverError(err, "save code")
	}
	n, err := s.q.SaveAuthCode(ctx, db.SaveAuthCodeParams{ID: requestID, CodeHash: hashToken(code), TtlSeconds: codeTTL.Seconds()})
	if err != nil {
		return serverError(err, "save code")
	}
	if n == 0 {
		return serverError(errors.New("the request isn't waiting for one"), "save code")
	}
	return nil
}

// AuthRequestByCode uses the code up. A second use means someone may have
// copied it, so that ends the sign-in it was for.
func (s *storage) AuthRequestByCode(ctx context.Context, code string) (op.AuthRequest, error) {
	call := tokenCallFrom(ctx)
	row, err := s.q.UseAuthCode(ctx, db.UseAuthCodeParams{CodeHash: hashToken(code), AppID: call.appID})
	if errors.Is(err, pgx.ErrNoRows) {
		n, err := s.q.EndReusedCodeSignIn(ctx, db.EndReusedCodeSignInParams{CodeHash: hashToken(code), AppID: call.appID})
		if err != nil {
			return nil, call.fail(fmt.Errorf("end sign-in: %w", err))
		}
		if n > 0 {
			slog.Warn("a sign-in code was used twice; ended that sign-in")
		}
		return nil, errors.New("the code is unknown, expired, or used")
	}
	if err != nil {
		return nil, call.fail(fmt.Errorf("use code: %w", err))
	}
	in, err := s.signIn(ctx, row.AppSessionID.Bytes)
	if err != nil {
		return nil, call.fail(err)
	}
	return authRequest{signIn: in, row: row}, nil
}

// DeleteAuthRequest does nothing, because a used request is kept to notice its
// code being used again.
func (s *storage) DeleteAuthRequest(context.Context, string) error { return nil }

// signIn loads a sign-in that is still good: the session it came from hasn't
// ended, and the person can still use the app.
func (s *storage) signIn(ctx context.Context, id uuid.UUID) (signIn, error) {
	row, err := s.q.GetAppSession(ctx, id)
	if err != nil {
		return signIn{}, fmt.Errorf("load sign-in: %w", err)
	}
	return signIn{
		id:        row.AppSession.ID,
		sessionID: row.AppSession.SessionID,
		appID:     row.AppSession.AppID,
		userID:    row.UserID,
		scopes:    row.AppSession.Scopes,
		at:        row.AppSession.SignedInAt.Time,
		method:    row.AppSession.Method,
		roles:     row.Roles,
	}, nil
}

func (s *storage) CreateAccessToken(ctx context.Context, req op.TokenRequest) (string, time.Time, error) {
	in, err := signInOf(req)
	if err != nil {
		return "", time.Time{}, err
	}
	if err := s.q.DeleteExpiredAccessTokens(ctx); err != nil {
		return "", time.Time{}, serverError(err, "delete expired tokens")
	}
	return createAccessToken(ctx, s.q, in)
}

func (s *storage) CreateAccessAndRefreshTokens(ctx context.Context, req op.TokenRequest, current string) (id, refresh string, expires time.Time, err error) {
	in, err := signInOf(req)
	if err != nil {
		return "", "", time.Time{}, err
	}
	if err := s.q.DeleteExpiredAccessTokens(ctx); err != nil {
		return "", "", time.Time{}, serverError(err, "delete expired tokens")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", "", time.Time{}, serverError(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if _, err := q.LockAppSession(ctx, in.id); errors.Is(err, pgx.ErrNoRows) {
		return "", "", time.Time{}, oidc.ErrInvalidGrant()
	} else if err != nil {
		return "", "", time.Time{}, serverError(err, "lock sign-in")
	}

	var parent []byte
	if current != "" {
		// They're kept to notice when an old one is used again, so an app could
		// fill the disk.
		n, err := q.CountRecentRefreshTokens(ctx, in.id)
		if err != nil {
			return "", "", time.Time{}, serverError(err, "count refresh tokens")
		}
		if n >= maxRefreshes {
			tokenCallFrom(ctx).busy = true
			return "", "", time.Time{}, oidc.ErrServerError().WithDescription("refreshed too often")
		}
		parent = hashToken(current)
		ok, err := replaceRefreshToken(ctx, q, parent)
		if err != nil {
			return "", "", time.Time{}, err
		}
		if !ok {
			if err := q.DeleteAppSession(ctx, in.id); err != nil {
				return "", "", time.Time{}, serverError(err, "end sign-in")
			}
			if err := tx.Commit(ctx); err != nil {
				return "", "", time.Time{}, serverError(err, "commit")
			}
			slog.Warn("a refresh token was used twice; ended that sign-in", "app", in.appID, "user", in.userID)
			return "", "", time.Time{}, oidc.ErrInvalidGrant().WithDescription("this refresh token was already used")
		}
	}
	id, expires, err = createAccessToken(ctx, q, in)
	if err != nil {
		return "", "", time.Time{}, err
	}
	refresh = newToken()
	if err := q.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		TokenHash: hashToken(refresh), AppSessionID: in.id, ParentHash: parent,
	}); err != nil {
		return "", "", time.Time{}, tokenError(err, "save refresh token")
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", time.Time{}, serverError(err, "commit")
	}
	return id, refresh, expires, nil
}

// replaceRefreshToken marks a token as traded in. ok is false when it was
// traded in before, which means two parties hold it.
//
// Within the grace period that is allowed as long as the token we answered with
// hasn't been used, since the app may never have received it. That token is
// ruled out at the same time, so if the first answer did reach someone, using
// it is what gives the copy away.
func replaceRefreshToken(ctx context.Context, q *db.Queries, hash []byte) (ok bool, err error) {
	t, err := q.LockRefreshToken(ctx, db.LockRefreshTokenParams{TokenHash: hash, GraceSeconds: refreshGrace.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, oidc.ErrInvalidGrant()
	}
	if err != nil {
		return false, serverError(err, "load refresh token")
	}
	if !t.Replaced {
		if err := q.ReplaceRefreshToken(ctx, hash); err != nil {
			return false, serverError(err, "replace refresh token")
		}
		return true, nil
	}
	if !t.InGrace {
		return false, nil
	}
	n, err := q.DropUnusedRefreshTokens(ctx, hash)
	if err != nil {
		return false, serverError(err, "drop refresh token")
	}
	return n > 0, nil
}

func createAccessToken(ctx context.Context, q *db.Queries, in signIn) (string, time.Time, error) {
	row, err := q.CreateAccessToken(ctx, db.CreateAccessTokenParams{
		AppSessionID: in.id, Scopes: in.scopes, TtlSeconds: accessTokenTTL.Seconds(),
	})
	if err != nil {
		return "", time.Time{}, tokenError(err, "save access token")
	}
	return row.ID.String(), row.ExpiresAt.Time, nil
}

// tokenError refuses a token whose sign-in ended while it was being made.
func tokenError(err error, doing string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return oidc.ErrInvalidGrant().WithParent(err)
	}
	return serverError(err, doing)
}

func signInOf(req any) (signIn, error) {
	r, ok := req.(interface{ details() signIn })
	if !ok {
		return signIn{}, serverError(fmt.Errorf("unexpected request %T", req), "make token")
	}
	return r.details(), nil
}

func (s *storage) TokenRequestByRefreshToken(ctx context.Context, token string) (op.RefreshTokenRequest, error) {
	id, err := s.q.GetRefreshTokenAppSession(ctx, hashToken(token))
	if err != nil {
		return nil, tokenCallFrom(ctx).fail(fmt.Errorf("load refresh token: %w", err))
	}
	in, err := s.signIn(ctx, id)
	if err != nil {
		return nil, tokenCallFrom(ctx).fail(err)
	}
	return &refreshRequest{in}, nil
}

// GetRefreshTokenInfo returns the sign-in as the token's ID, since revoking a
// refresh token ends all of it.
func (s *storage) GetRefreshTokenInfo(ctx context.Context, clientID, token string) (userID, tokenID string, err error) {
	id, err := s.q.GetRefreshTokenAppSession(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", op.ErrInvalidRefreshToken
	}
	if err != nil {
		return "", "", fmt.Errorf("load refresh token: %w", err)
	}
	in, err := s.signIn(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && in.GetClientID() != clientID {
		return "", "", op.ErrInvalidRefreshToken
	}
	if err != nil {
		return "", "", err
	}
	return in.GetSubject(), refreshPrefix + id.String(), nil
}

// refreshPrefix tells RevokeToken that it was given a sign-in rather than an
// access token.
const refreshPrefix = "refresh:"

func (s *storage) RevokeToken(ctx context.Context, tokenOrID, userID, clientID string) *oidc.Error {
	// Without a user, the library couldn't read the token. The spec has that
	// succeed, since the token is no good either way.
	if userID == "" {
		return nil
	}
	fail := func(err error) *oidc.Error { return oidc.ErrServerError().WithParent(err) }
	if raw, ok := strings.CutPrefix(tokenOrID, refreshPrefix); ok {
		id, err := uuid.Parse(raw)
		if err != nil {
			return fail(err)
		}
		if err := s.q.DeleteAppSession(ctx, id); err != nil {
			return fail(err)
		}
		return nil
	}
	id, err := uuid.Parse(tokenOrID)
	if err != nil {
		return nil
	}
	appID, err := uuid.Parse(clientID)
	if err != nil {
		return fail(err)
	}
	if err := s.q.DeleteAppAccessToken(ctx, db.DeleteAppAccessTokenParams{ID: id, AppID: appID}); err != nil {
		return fail(err)
	}
	return nil
}

func (s *storage) SigningKey(context.Context) (op.SigningKey, error) {
	return s.keys.current(), nil
}

func (s *storage) SignatureAlgorithms(context.Context) ([]jose.SignatureAlgorithm, error) {
	return []jose.SignatureAlgorithm{jose.RS256}, nil
}

func (s *storage) KeySet(context.Context) ([]op.Key, error) {
	keys := s.keys.all()
	out := make([]op.Key, len(keys))
	for i, k := range keys {
		out[i] = publicKey{k}
	}
	return out, nil
}

func (s *storage) GetClientByClientID(ctx context.Context, clientID string) (op.Client, error) {
	id, err := uuid.Parse(clientID)
	if err != nil {
		return nil, oidc.ErrInvalidClient().WithDescription("unknown client")
	}
	row, err := s.q.GetApp(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, oidc.ErrInvalidClient().WithDescription("unknown client")
	}
	if err != nil {
		return nil, serverError(err, "load app")
	}
	return client{row}, nil
}

func (s *storage) AuthorizeClientIDSecret(ctx context.Context, clientID, secret string) error {
	id, err := uuid.Parse(clientID)
	if err != nil {
		return errors.New("unknown client")
	}
	err = app.CheckSecret(ctx, s.q, id, secret)
	if err != nil && !errors.Is(err, app.ErrWrongSecret) {
		return serverError(err, "check secret")
	}
	return err
}

// SetUserinfoFromRequest fills in the ID token.
func (s *storage) SetUserinfoFromRequest(_ context.Context, info *oidc.UserInfo, req op.IDTokenRequest, _ []string) error {
	in, err := signInOf(req)
	if err != nil {
		return err
	}
	info.Subject = in.GetSubject()
	info.AppendClaims("sid", in.sessionID.String())
	info.AppendClaims("roles", in.roles)
	return nil
}

func (s *storage) SetUserinfoFromScopes(context.Context, *oidc.UserInfo, string, string, []string) error {
	return nil
}

func (s *storage) Health(ctx context.Context) error { return s.pool.Ping(ctx) }

// The library asks for the rest for endpoints that aren't served.
var errNotServed = errors.New("not supported")

func (s *storage) AuthRequestByID(context.Context, string) (op.AuthRequest, error) {
	return nil, errNotServed
}

func (s *storage) TerminateSession(context.Context, string, string) error { return errNotServed }

func (s *storage) SetUserinfoFromToken(context.Context, *oidc.UserInfo, string, string, string) error {
	return errNotServed
}

func (s *storage) SetIntrospectionFromToken(context.Context, *oidc.IntrospectionResponse, string, string, string) error {
	return errNotServed
}

func (s *storage) GetPrivateClaimsFromScopes(context.Context, string, string, []string) (map[string]any, error) {
	return nil, errNotServed
}

func (s *storage) GetKeyByIDAndClientID(context.Context, string, string) (*jose.JSONWebKey, error) {
	return nil, errNotServed
}

func (s *storage) ValidateJWTProfileScopes(context.Context, string, []string) ([]string, error) {
	return nil, errNotServed
}
