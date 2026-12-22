package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

const (
	// signInRequestTTL is long because the sign-in page asks as soon as it opens,
	// so that browsers can suggest a passkey in the username box.
	signInRequestTTL = time.Hour
	setupRequestTTL  = 10 * time.Minute
	maxPasskeys      = 20
	// maxCredential is far more than any browser sends.
	maxCredential = 16 << 10
)

var (
	errPasskeyExpired = connect.NewError(connect.CodeFailedPrecondition, errors.New("that took too long. Try again"))
	errPasskeyGone    = connect.NewError(connect.CodeNotFound, errors.New("that passkey isn't linked to an account anymore. Sign in another way"))
	errPasskeyBad     = connect.NewError(connect.CodeInvalidArgument, errors.New("we couldn't check that passkey. Try again, or use another way"))
)

// PasskeyService signs people in with passkeys, and lets them manage theirs. It
// shares its limits and emails with the rest of sign-in.
type PasskeyService struct {
	authv1connect.UnimplementedPasskeyServiceHandler
	*Service
	web *webauthn.WebAuthn
	// startLimit is loose because every visit to the sign-in page starts one.
	startLimit *failureLimiter
	failLimit  *failureLimiter
}

// NewPasskeyService makes passkeys that only work on the sign-in site. Its host
// is saved in every passkey, so changing it breaks them all.
func NewPasskeyService(s *Service, signInURL string) (*PasskeyService, error) {
	u, err := url.Parse(signInURL)
	if err != nil {
		return nil, fmt.Errorf("read address: %w", err)
	}
	web, err := webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: "Wisconsin AUV",
		RPOrigins:     []string{u.Scheme + "://" + bareHost(u.Host, u.Scheme)},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			// Without this they would have to type a username first.
			RequireResidentKey: protocol.ResidentKeyRequired(),
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			// A passkey replaces the password, so having the device isn't enough.
			UserVerification: protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("set up passkeys: %w", err)
	}
	return &PasskeyService{
		Service:    s,
		web:        web,
		startLimit: newFailureLimiter(1000, 15*time.Minute),
		failLimit:  newFailureLimiter(100, 15*time.Minute),
	}, nil
}

// passkeyOwner is an account as the WebAuthn library wants it.
type passkeyOwner struct {
	user     db.User
	passkeys []db.Passkey
}

func (o passkeyOwner) WebAuthnID() []byte          { return o.user.ID[:] }
func (o passkeyOwner) WebAuthnName() string        { return o.user.Username }
func (o passkeyOwner) WebAuthnDisplayName() string { return o.user.Name }

func (o passkeyOwner) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, len(o.passkeys))
	for i, p := range o.passkeys {
		transports := make([]protocol.AuthenticatorTransport, len(p.Transports))
		for j, t := range p.Transports {
			transports[j] = protocol.AuthenticatorTransport(t)
		}
		out[i] = webauthn.Credential{
			ID:        p.CredentialID,
			PublicKey: p.PublicKey,
			Transport: transports,
			Flags:     webauthn.CredentialFlags{BackupEligible: p.BackupEligible, BackupState: p.BackedUp},
			Authenticator: webauthn.Authenticator{
				AAGUID:    p.Aaguid[:],
				SignCount: uint32(p.SignCount), //nolint:gosec // it was one when it was saved
			},
		}
	}
	return out
}

// saveRequest keeps what a browser is asked to sign, and returns its ID and the
// options to send. user is zero for a sign-in.
func (s *PasskeyService) saveRequest(ctx context.Context, user uuid.UUID, options any, session *webauthn.SessionData, ttl time.Duration) (id, sent string, err error) {
	raw, err := json.Marshal(options)
	if err != nil {
		return "", "", rpc.Internal(err, "encode passkey options")
	}
	data, err := json.Marshal(session)
	if err != nil {
		return "", "", rpc.Internal(err, "encode passkey request")
	}
	if err := s.q.DeleteExpiredPasskeyRequests(ctx); err != nil {
		return "", "", rpc.Internal(err, "delete expired passkey requests")
	}
	saved, err := s.q.CreatePasskeyRequest(ctx, db.CreatePasskeyRequestParams{
		UserID:     pgtype.UUID{Bytes: user, Valid: user != uuid.Nil},
		Data:       data,
		TtlSeconds: int32(ttl.Seconds()),
	})
	if err != nil {
		return "", "", rpc.Internal(err, "save passkey request")
	}
	return saved.String(), string(raw), nil
}

// takeRequest uses up a request, whether or not what was signed turns out right.
func (s *PasskeyService) takeRequest(ctx context.Context, user uuid.UUID, rawID string) (webauthn.SessionData, error) {
	id, err := rpc.ParseID(rawID, "request")
	if err != nil {
		return webauthn.SessionData{}, err
	}
	data, err := s.q.TakePasskeyRequest(ctx, db.TakePasskeyRequestParams{
		ID: id, UserID: pgtype.UUID{Bytes: user, Valid: user != uuid.Nil},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return webauthn.SessionData{}, errPasskeyExpired
	}
	if err != nil {
		return webauthn.SessionData{}, rpc.Internal(err, "load passkey request")
	}
	var session webauthn.SessionData
	if err := json.Unmarshal(data, &session); err != nil {
		return webauthn.SessionData{}, rpc.Internal(err, "read passkey request")
	}
	return session, nil
}

// refused hides why a passkey was turned down, which only helps someone making
// one up, and logs it.
func refused(ctx context.Context, doing string, err error) error {
	attrs := []any{"err", err}
	if perr, ok := errors.AsType[*protocol.Error](err); ok {
		attrs = append(attrs, "info", perr.DevInfo)
	}
	slog.WarnContext(ctx, doing, attrs...)
	return errPasskeyBad
}

func (s *PasskeyService) StartPasskeySignIn(ctx context.Context, _ *authv1.StartPasskeySignInRequest) (*authv1.StartPasskeySignInResponse, error) {
	if blocked, wait := s.startLimit.attempt(limitKey(s.clientIP(ctx))); blocked {
		return nil, tooMany("sign-ins from your network", wait)
	}
	options, session, err := s.web.BeginDiscoverableLogin()
	if err != nil {
		return nil, rpc.Internal(err, "start passkey sign-in")
	}
	id, sent, err := s.saveRequest(ctx, uuid.Nil, options.Response, session, signInRequestTTL)
	if err != nil {
		return nil, err
	}
	return &authv1.StartPasskeySignInResponse{RequestId: id, Options: sent}, nil
}

func (s *PasskeyService) FinishPasskeySignIn(ctx context.Context, req *authv1.FinishPasskeySignInRequest) (*authv1.FinishPasskeySignInResponse, error) {
	ip := limitKey(s.clientIP(ctx))
	if blocked, wait := s.failLimit.attempt(ip); blocked {
		return nil, tooMany("failed sign-ins", wait)
	}
	if len(req.GetCredential()) > maxCredential {
		return nil, errPasskeyBad
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes([]byte(req.GetCredential()))
	if err != nil {
		return nil, refused(ctx, "read passkey", err)
	}
	session, err := s.takeRequest(ctx, uuid.Nil, req.GetRequestId())
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	passkey, user, err := lockPasskey(ctx, q, parsed.RawID)
	if err != nil {
		return nil, err
	}
	_, used, err := s.web.ValidatePasskeyLogin(func(_, _ []byte) (webauthn.User, error) {
		return passkeyOwner{user, []db.Passkey{passkey}}, nil
	}, session, parsed)
	if err != nil {
		return nil, refused(ctx, "check passkey", err)
	}
	if used.Authenticator.CloneWarning {
		return nil, refused(ctx, "check passkey", fmt.Errorf("passkey %s was used %d times, but says %d, so there may be a copy",
			passkey.ID, passkey.SignCount, parsed.Response.AuthenticatorData.Counter))
	}
	s.failLimit.forgive(ip)
	if user.Disabled {
		return nil, errAccountOff
	}
	passkey, err = q.UsePasskey(ctx, db.UsePasskeyParams{
		ID: passkey.ID, SignCount: int64(used.Authenticator.SignCount), BackedUp: used.Flags.BackupState,
	})
	if err != nil {
		return nil, rpc.Internal(err, "update passkey")
	}
	cookie, err := s.opts().Cookies.StartSession(ctx, q, user.ID, MethodPasskey)
	if err != nil {
		return nil, rpc.Internal(err, "start session")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	setCookie(ctx, cookie)
	setCookie(ctx, s.opts().Cookies.LastLogin(MethodPasskey))
	return &authv1.FinishPasskeySignInResponse{Passkey: PasskeyToProto(passkey)}, nil
}

// lockPasskey finds a passkey and locks its account.
func lockPasskey(ctx context.Context, q *db.Queries, credential []byte) (db.Passkey, db.User, error) {
	fail := func(err error, doing string) (db.Passkey, db.User, error) {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Passkey{}, db.User{}, errPasskeyGone
		}
		return db.Passkey{}, db.User{}, rpc.Internal(err, doing)
	}
	passkey, err := q.GetPasskeyByCredential(ctx, credential)
	if err != nil {
		return fail(err, "load passkey")
	}
	user, err := q.LockUser(ctx, passkey.UserID)
	if err != nil {
		return fail(err, "lock user")
	}
	// It may have been removed while this waited for the lock.
	if passkey, err = q.GetPasskeyByCredential(ctx, credential); err != nil {
		return fail(err, "load passkey")
	}
	return passkey, user, nil
}

func (s *PasskeyService) StartPasskeySetup(ctx context.Context, _ *authv1.StartPasskeySetupRequest) (*authv1.StartPasskeySetupResponse, error) {
	if err := RequireRecent(ctx); err != nil {
		return nil, err
	}
	if blocked, wait := s.startLimit.attempt("setup " + CallerID(ctx).String()); blocked {
		return nil, tooMany("tries", wait)
	}
	sess, _ := SessionFrom(ctx)
	passkeys, err := s.q.ListPasskeys(ctx, sess.User.ID)
	if err != nil {
		return nil, rpc.Internal(err, "list passkeys")
	}
	if err := roomForPasskey(passkeys); err != nil {
		return nil, err
	}
	owner := passkeyOwner{sess.User, passkeys}
	options, session, err := s.web.BeginRegistration(owner,
		webauthn.WithExclusions(webauthn.Credentials(owner.WebAuthnCredentials()).CredentialDescriptors()))
	if err != nil {
		return nil, rpc.Internal(err, "start passkey setup")
	}
	id, sent, err := s.saveRequest(ctx, sess.User.ID, options.Response, session, setupRequestTTL)
	if err != nil {
		return nil, err
	}
	return &authv1.StartPasskeySetupResponse{RequestId: id, Options: sent}, nil
}

func roomForPasskey(have []db.Passkey) error {
	if len(have) < maxPasskeys {
		return nil
	}
	return connect.NewError(connect.CodeFailedPrecondition,
		fmt.Errorf("an account can have %d passkeys. Remove one you don't use first", maxPasskeys))
}

func (s *PasskeyService) FinishPasskeySetup(ctx context.Context, req *authv1.FinishPasskeySetupRequest) (*authv1.FinishPasskeySetupResponse, error) {
	if err := RequireRecent(ctx); err != nil {
		return nil, err
	}
	if len(req.GetCredential()) > maxCredential {
		return nil, errPasskeyBad
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes([]byte(req.GetCredential()))
	if err != nil {
		return nil, refused(ctx, "read new passkey", err)
	}
	session, err := s.takeRequest(ctx, CallerID(ctx), req.GetRequestId())
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	user, err := lockCaller(ctx, q)
	if err != nil {
		return nil, err
	}
	passkeys, err := q.ListPasskeys(ctx, user.ID)
	if err != nil {
		return nil, rpc.Internal(err, "list passkeys")
	}
	if err := roomForPasskey(passkeys); err != nil {
		return nil, err
	}
	credential, err := s.web.CreateCredential(passkeyOwner{user: user}, session, parsed)
	if err != nil {
		return nil, refused(ctx, "check new passkey", err)
	}
	passkey, err := q.CreatePasskey(ctx, newPasskey(ctx, user.ID, credential))
	if DuplicateError(err) != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("that passkey is already on an account"))
	}
	if err != nil {
		return nil, rpc.Internal(err, "save passkey")
	}
	if blocked, wait := s.profileLimit.attempt("passkey " + user.ID.String()); blocked {
		return nil, tooMany("changes to your passkeys", wait)
	}
	if err := recordOwn(ctx, q, user, AuditPasskeyAdd, PasskeyDetails(passkey)); err != nil {
		return nil, rpc.Internal(err, "record change")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	s.notifyPasskey(ctx, user, passkey)
	return &authv1.FinishPasskeySetupResponse{Passkey: PasskeyToProto(passkey)}, nil
}

func newPasskey(ctx context.Context, owner uuid.UUID, c *webauthn.Credential) db.CreatePasskeyParams {
	// Not every key says what made it.
	aaguid, err := uuid.FromBytes(c.Authenticator.AAGUID)
	if err != nil {
		aaguid = uuid.Nil
	}
	transports := []string{}
	for _, t := range c.Transport {
		// The browser reports these, so they could be anything.
		if slices.Contains(knownTransports, t) {
			transports = append(transports, string(t))
		}
	}
	return db.CreatePasskeyParams{
		UserID:         owner,
		CredentialID:   c.ID,
		PublicKey:      c.PublicKey,
		Aaguid:         aaguid,
		Transports:     transports,
		SignCount:      int64(c.Authenticator.SignCount),
		BackupEligible: c.Flags.BackupEligible,
		BackedUp:       c.Flags.BackupState,
		UserAgent:      storedUserAgent(ctx),
	}
}

func (s *PasskeyService) ListMyPasskeys(ctx context.Context, _ *authv1.ListMyPasskeysRequest) (*authv1.ListMyPasskeysResponse, error) {
	out, err := ListPasskeys(ctx, s.q, CallerID(ctx))
	if err != nil {
		return nil, err
	}
	return &authv1.ListMyPasskeysResponse{Passkeys: out}, nil
}

func (s *PasskeyService) RemoveMyPasskey(ctx context.Context, req *authv1.RemoveMyPasskeyRequest) (*authv1.RemoveMyPasskeyResponse, error) {
	id, err := rpc.ParseID(req.GetId(), "passkey")
	if err != nil {
		return nil, err
	}
	if err := RequireRecent(ctx); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	user, err := lockCaller(ctx, q)
	if err != nil {
		return nil, err
	}
	passkey, err := q.DeletePasskey(ctx, db.DeletePasskeyParams{ID: id, UserID: user.ID})
	if err != nil {
		return nil, rpc.DBError(err, "passkey")
	}
	left, err := q.GetUserDetails(ctx, user.ID)
	if err != nil {
		return nil, rpc.Internal(err, "load account details")
	}
	// Emailed codes get anyone back in, when there are any.
	if s.opts().Mailer == nil && !left.HasPassword && !left.SlackLinked && !left.HasPasskey {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this is the only way into your account. Set a password first"))
	}
	if err := recordOwn(ctx, q, user, AuditPasskeyRemove, PasskeyDetails(passkey)); err != nil {
		return nil, rpc.Internal(err, "record change")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	return &authv1.RemoveMyPasskeyResponse{}, nil
}
