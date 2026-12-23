package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

var (
	errBadLogin   = connect.NewError(connect.CodeUnauthenticated, errors.New("that username and password don't match. Check both and try again"))
	errAccountOff = connect.NewError(connect.CodePermissionDenied, errors.New("an admin turned off this account. Ask them if that's a mistake"))
)

type Options struct {
	Cookies Cookies
	// SignInURL and AccountURL are where browsers reach each site.
	SignInURL   string
	AccountURL  string
	AllowSignup bool
	// SignupEmailDomain is empty when any email may be used.
	SignupEmailDomain string
	// RequireVerifiedEmail has accounts enter a code from their email before
	// using the app. It needs a Mailer.
	RequireVerifiedEmail bool
	// Mailer is nil when the API can't send email, which turns off password
	// resets and sign-in codes.
	Mailer         email.Sender
	TeamName       string
	SlackEnabled   bool
	TestAccounts   bool
	ClientIPHeader string
	// CodeKey hashes emailed codes.
	CodeKey [32]byte
}

type Service struct {
	authv1connect.UnimplementedAuthServiceHandler
	pool *pgxpool.Pool
	q    *db.Queries
	opts func() Options
	// Wrong passwords are limited per IP on one account and on all of them.
	// The limit on an account from everywhere is much looser, or anyone could
	// keep its owner out.
	guessLimit   *failureLimiter
	ipLimit      *failureLimiter
	accountLimit *failureLimiter
	// Emailed codes are limited per IP for requests and wrong guesses, loosely
	// enough that one person can't easily use up a whole campus network's. Emails
	// are limited per account and who asked, and more loosely per inbox, so
	// that nobody can flood one or easily use up its owner's codes. mailLimit
	// keeps one IP from using up everything the email provider will send.
	requestLimit  *failureLimiter
	codeFailLimit *failureLimiter
	mailLimit     *failureLimiter
	sendLimit     *failureLimiter
	inboxLimit    *failureLimiter
	noticeLimit   *failureLimiter
	// takenLimit and signupTaken count names and emails that turned out to be
	// taken, per account and per IP, so they can't be used to check many for
	// accounts.
	takenLimit  *failureLimiter
	signupTaken *failureLimiter
	// profileLimit keeps someone from filling the audit log.
	profileLimit *failureLimiter
	// signupLimit is loose enough for a whole meeting to sign up on one
	// network.
	signupLimit *failureLimiter
	// confirmLimit stops someone with a stolen session from guessing the
	// account's password.
	confirmLimit *failureLimiter
}

func NewService(pool *pgxpool.Pool, opts func() Options) *Service {
	return &Service{
		pool:          pool,
		q:             db.New(pool),
		opts:          opts,
		guessLimit:    newFailureLimiter(5, 15*time.Minute),
		ipLimit:       newFailureLimiter(100, 15*time.Minute),
		accountLimit:  newFailureLimiter(100, 15*time.Minute),
		requestLimit:  newFailureLimiter(100, 15*time.Minute),
		codeFailLimit: newFailureLimiter(100, 15*time.Minute),
		mailLimit:     newFailureLimiter(300, 24*time.Hour),
		sendLimit:     newFailureLimiter(5, time.Hour),
		inboxLimit:    newFailureLimiter(10, time.Hour),
		noticeLimit:   newFailureLimiter(5, time.Hour),
		takenLimit:    newFailureLimiter(10, 15*time.Minute),
		signupTaken:   newFailureLimiter(50, 15*time.Minute),
		profileLimit:  newFailureLimiter(30, time.Hour),
		signupLimit:   newFailureLimiter(100, time.Hour),
		confirmLimit:  newFailureLimiter(5, 15*time.Minute),
	}
}

func setCookie(ctx context.Context, c *http.Cookie) {
	if info, ok := connect.CallInfoForHandlerContext(ctx); ok {
		info.ResponseHeader().Add("Set-Cookie", c.String())
	}
}

func (s *Service) GetSession(ctx context.Context, _ *authv1.GetSessionRequest) (*authv1.GetSessionResponse, error) {
	out := &authv1.GetSessionResponse{
		SlackEnabled:  s.opts().SlackEnabled,
		SignupEnabled: s.opts().AllowSignup,
		TeamName:      s.opts().TeamName,
		AuthUrl:       s.opts().SignInURL,
		IdUrl:         s.opts().AccountURL,

		SignupEmailDomain:         s.opts().SignupEmailDomain,
		EmailVerificationRequired: s.opts().RequireVerifiedEmail,
		EmailCodesEnabled:         s.opts().Mailer != nil,
		TestAccountsEnabled:       s.opts().TestAccounts,
	}
	if sess, ok := SessionFrom(ctx); ok {
		user, err := ToProto(ctx, s.q, sess.User)
		if err != nil {
			return nil, err
		}
		out.User = user
		out.SignedInAt = timestamppb.New(sess.SignedInAt)
		// Package preference imports this one, so its key is spelled out here.
		theme, err := s.q.GetUserPreference(ctx, db.GetUserPreferenceParams{UserID: sess.User.ID, Key: "theme"})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, rpc.Internal(err, "load theme")
		}
		if t := field.Format(theme); t != "auto" {
			out.Theme = t
		}
	}
	if !out.SignupEnabled {
		open, err := s.q.ApprovedSignupOpen(ctx)
		if err != nil {
			return nil, rpc.Internal(err, "check approved emails")
		}
		out.ApprovedSignupOpen = open
	}
	return out, nil
}

func (s *Service) GetWaitingApp(ctx context.Context, req *authv1.GetWaitingAppRequest) (*authv1.GetWaitingAppResponse, error) {
	id, err := rpc.ParseID(req.GetRequestId(), "request")
	if err != nil {
		return nil, err
	}
	app, err := s.q.GetWaitingApp(ctx, id)
	if err != nil {
		return nil, rpc.DBError(err, "sign-in")
	}
	return &authv1.GetWaitingAppResponse{App: AppSummary(app)}, nil
}

func (s *Service) Login(ctx context.Context, req *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	login := normalizeLogin(req.GetLogin())
	ip := limitKey(s.clientIP(ctx))
	// A username and an email are counted apart even if they are one account's,
	// since a shared limit would tell that they are.
	guess := login + " " + ip
	if blocked, wait := attemptAll(limit{s.ipLimit, ip}, limit{s.guessLimit, guess}, limit{s.accountLimit, login}); blocked {
		return nil, tooMany("failed sign-ins", wait)
	}

	user, err := s.q.GetUserByLogin(ctx, login)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, rpc.Internal(err, "load user")
	}
	// An unknown login still looks up and checks a password, so it takes as
	// long to reject as a wrong password on a real account.
	hash, err := s.q.GetPasswordHash(ctx, user.ID)
	hasPassword := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		hash = dummyHash
	} else if err != nil {
		return nil, rpc.Internal(err, "load password")
	}
	ok, err := CheckPassword(hash, req.GetPassword())
	if err != nil {
		return nil, rpc.Internal(err, "check password")
	}
	if !ok || !hasPassword {
		return nil, errBadLogin
	}
	s.guessLimit.clear(guess)
	s.ipLimit.forgive(ip)
	s.accountLimit.forgive(login)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if user, err = q.LockUser(ctx, user.ID); errors.Is(err, pgx.ErrNoRows) {
		return nil, errBadLogin
	} else if err != nil {
		return nil, rpc.Internal(err, "lock user")
	}
	if user.Disabled {
		return nil, errAccountOff
	}
	if now, err := passwordHash(ctx, q, user.ID); err != nil {
		return nil, err
	} else if now != hash {
		return nil, errBadLogin
	}
	out, err := ToProto(ctx, q, user)
	if err != nil {
		return nil, err
	}
	cookie, err := s.opts().Cookies.StartSession(ctx, q, user.ID, MethodPassword)
	if err != nil {
		return nil, rpc.Internal(err, "start session")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	setCookie(ctx, cookie)
	setCookie(ctx, s.opts().Cookies.LastLogin(MethodPassword))
	return &authv1.LoginResponse{User: out}, nil
}

// normalizeLogin is a username or email as accounts store it, or empty if it's
// too long to be either.
func normalizeLogin(login string) string {
	login = strings.ToLower(strings.TrimSpace(login))
	if len(login) > maxEmailLen {
		return ""
	}
	return login
}

// passwordHash is empty if they have no password.
func passwordHash(ctx context.Context, q *db.Queries, id uuid.UUID) (string, error) {
	hash, err := q.GetPasswordHash(ctx, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", rpc.Internal(err, "load password")
	}
	return hash, nil
}

// lockCaller locks the caller's account, and refuses if their session ended
// after this call was let in.
func lockCaller(ctx context.Context, q *db.Queries) (db.User, error) {
	sess, _ := SessionFrom(ctx)
	user, err := q.LockUser(ctx, sess.User.ID)
	if err != nil {
		return db.User{}, rpc.DBError(err, "user")
	}
	ok, err := q.SessionExists(ctx, db.SessionExistsParams{ID: sess.ID, UserID: user.ID})
	if err != nil {
		return db.User{}, rpc.Internal(err, "check session")
	}
	if !ok {
		return db.User{}, connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to continue"))
	}
	return user, nil
}

func (s *Service) clientIP(ctx context.Context) string {
	info, ok := connect.CallInfoForHandlerContext(ctx)
	if !ok {
		return ""
	}
	return clientIP(info.Peer().Addr, info.RequestHeader(), s.opts().ClientIPHeader)
}

// clientIP reads the proxy header only when one is configured. Otherwise any
// client could send it and pick a new address to dodge the per-IP limit.
func clientIP(peer string, h http.Header, header string) string {
	if header != "" {
		// Anything else, such as a list that a client could add to, would let it
		// pick what it's limited by.
		if ip, err := netip.ParseAddr(strings.TrimSpace(h.Get(header))); err == nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(peer)
	if err != nil {
		return peer
	}
	return host
}

func (s *Service) Register(ctx context.Context, req *authv1.RegisterRequest) (*authv1.RegisterResponse, error) {
	ip := limitKey(s.clientIP(ctx))
	// Counted until it's clear that nothing was taken, so that many sign-ups at
	// once can't all find out.
	if blocked, wait := s.signupTaken.attempt(ip); blocked {
		return nil, tooMany("sign-ups with a username or email that's in use", wait)
	}
	taken := false
	defer func() {
		if !taken {
			s.signupTaken.forgive(ip)
		}
	}()
	p, err := NormalizeProfile(req.GetName(), req.GetUsername(), req.GetEmail())
	if err != nil {
		return nil, rpc.Invalid("%s", err)
	}
	if err := ValidatePassword(req.GetPassword()); err != nil {
		return nil, rpc.Invalid("%s", err)
	}
	if blocked, wait := s.signupLimit.attempt(ip); blocked {
		return nil, tooMany("sign-ups from your network", wait)
	}
	rules := signupRules{allowSignup: s.opts().AllowSignup, emailDomain: s.opts().SignupEmailDomain}
	invite := strings.TrimSpace(req.GetInviteToken())
	// Hashing is slow, so it's only done for someone who may sign up, and
	// without a transaction open.
	if err := s.maySignUp(ctx, rules, invite, p.Email); err != nil {
		return nil, err
	}
	hash, err := HashPassword(req.GetPassword())
	if err != nil {
		return nil, rpc.Internal(err, "hash password")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	g, err := grantSignup(ctx, q, rules, invite, p.Email, true)
	if err != nil {
		return nil, signupError(err)
	}
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Name: p.Name, Username: p.Username, Email: p.Email,
	})
	if err != nil {
		if dup := DuplicateError(err); dup != nil {
			taken = true
			return nil, dup
		}
		return nil, rpc.Internal(err, "create user")
	}
	if err := q.SetPassword(ctx, db.SetPasswordParams{UserID: user.ID, Hash: hash}); err != nil {
		return nil, rpc.Internal(err, "set password")
	}
	if err := g.record(ctx, q, user, MethodPassword); err != nil {
		return nil, rpc.Internal(err, "redeem invite")
	}
	// Sent before commit so the account isn't created when the email fails.
	if s.opts().RequireVerifiedEmail {
		err := s.sendCode(ctx, q, user, user.Email, purposeVerify, true, s.origin(ctx))
		if connect.CodeOf(err) == connect.CodeResourceExhausted {
			// Someone else can use up an inbox's codes, which mustn't keep its
			// owner from signing up. A sign-in code verifies the email too.
			if err := q.DeleteEmailCode(ctx, db.DeleteEmailCodeParams{UserID: user.ID, Purpose: purposeVerify}); err != nil {
				return nil, rpc.Internal(err, "delete code")
			}
		} else if err != nil {
			return nil, err
		}
	}
	cookie, err := s.opts().Cookies.StartSession(ctx, q, user.ID, MethodPassword)
	if err != nil {
		return nil, rpc.Internal(err, "start session")
	}
	out, err := ToProto(ctx, q, user)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	setCookie(ctx, cookie)
	setCookie(ctx, s.opts().Cookies.LastLogin(MethodPassword))
	return &authv1.RegisterResponse{User: out}, nil
}

func (s *Service) maySignUp(ctx context.Context, rules signupRules, invite, email string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := grantSignup(ctx, s.q.WithTx(tx), rules, invite, email, true); err != nil {
		return signupError(err)
	}
	return nil
}

func signupError(err error) error {
	var domain errDomain
	switch {
	case errors.Is(err, errInviteUsed):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, errClosed):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.As(err, &domain):
		return rpc.Invalid("%s", err)
	}
	return rpc.Internal(err, "check sign-up")
}

func (s *Service) Logout(ctx context.Context, _ *authv1.LogoutRequest) (*authv1.LogoutResponse, error) {
	if sess, ok := SessionFrom(ctx); ok {
		if err := s.q.DeleteSession(ctx, sess.ID); err != nil {
			return nil, rpc.Internal(err, "delete session")
		}
	}
	setCookie(ctx, s.opts().Cookies.Clear(ctx))
	return &authv1.LogoutResponse{}, nil
}

func (s *Service) UpdateProfile(ctx context.Context, req *authv1.UpdateProfileRequest) (*authv1.UpdateProfileResponse, error) {
	p, err := NormalizeProfile(req.GetName(), req.GetUsername(), req.GetEmail())
	if err != nil {
		return nil, rpc.Invalid("%s", err)
	}
	caller := CallerID(ctx).String()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	current, err := lockCaller(ctx, q)
	if err != nil {
		return nil, err
	}
	// Checked with the account locked, so that many calls at once can't all pass.
	if blocked, wait := s.takenLimit.blocked(caller); blocked {
		return nil, tooMany("changes to a username or email that's in use", wait)
	}
	newEmail := p.Email
	if newEmail != current.Email && !InEmailDomain(newEmail, s.opts().SignupEmailDomain) {
		return nil, rpc.Invalid("use your @%s email", s.opts().SignupEmailDomain)
	}
	if newEmail != current.Email {
		if err := RequireRecent(ctx); err != nil {
			return nil, err
		}
		// Typing an approved email doesn't make it theirs, and leaving it would
		// keep its owner from signing up.
		if !current.EmailVerifiedAt.Valid {
			approved, err := q.SignedUpApproved(ctx, db.SignedUpApprovedParams{
				Email: current.Email, UsedBy: pgtype.UUID{Bytes: current.ID, Valid: true},
			})
			if err != nil {
				return nil, rpc.Internal(err, "check approved email")
			}
			if approved {
				return nil, connect.NewError(connect.CodeFailedPrecondition,
					fmt.Errorf("an admin approved %s to sign up, so it has to be verified before you can change it", current.Email))
			}
		}
	}
	// A verified email stays until the new one is verified too.
	keepEmail := s.opts().RequireVerifiedEmail && current.EmailVerifiedAt.Valid
	if keepEmail {
		p.Email = current.Email
	}
	user, err := q.UpdateUserProfile(ctx, db.UpdateUserProfileParams{
		ID: current.ID, Name: p.Name, Username: p.Username, Email: p.Email,
	})
	if err != nil {
		if dup := DuplicateError(err); dup != nil {
			s.takenLimit.fail(caller)
			return nil, dup
		}
		return nil, rpc.DBError(err, "user")
	}

	var sendTo, pending string
	switch {
	case !s.opts().RequireVerifiedEmail:
	case keepEmail && newEmail != current.Email:
		taken, err := q.EmailInUse(ctx, db.EmailInUseParams{Email: newEmail, ID: current.ID})
		if err != nil {
			return nil, rpc.Internal(err, "check email")
		}
		if taken {
			s.takenLimit.fail(caller)
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("an account with that email already exists"))
		}
		if user, err = q.SetPendingEmail(ctx, db.SetPendingEmailParams{ID: current.ID, PendingEmail: text(newEmail)}); err != nil {
			return nil, rpc.Internal(err, "set pending email")
		}
		sendTo, pending = newEmail, newEmail
	case keepEmail && current.PendingEmail.Valid:
		// Saving the current email again cancels the change.
		if user, err = q.SetPendingEmail(ctx, db.SetPendingEmailParams{ID: current.ID}); err != nil {
			return nil, rpc.Internal(err, "clear pending email")
		}
		if err := q.DeleteEmailCode(ctx, db.DeleteEmailCodeParams{UserID: current.ID, Purpose: purposeVerify}); err != nil {
			return nil, rpc.Internal(err, "delete code")
		}
	case newEmail != current.Email:
		sendTo = newEmail
	}
	if changes := profileChanges(current, user, pending); len(changes) > 0 {
		if blocked, wait := s.profileLimit.attempt(caller); blocked {
			return nil, tooMany("changes", wait)
		}
		if err := recordOwn(ctx, q, user, auditProfile, changes); err != nil {
			return nil, rpc.Internal(err, "record change")
		}
	}
	if sendTo != "" {
		if err := s.sendCode(ctx, q, user, sendTo, purposeVerify, true, s.origin(ctx)); err != nil {
			return nil, err
		}
	}
	out, err := ToProto(ctx, q, user)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	// With verification on, the address was either never verified, so it may
	// not be theirs, or hasn't changed yet.
	if user.Email != current.Email && !s.opts().RequireVerifiedEmail {
		s.notifyEmail(ctx, current, user)
	}
	return &authv1.UpdateProfileResponse{User: out}, nil
}

func (s *Service) ChangePassword(ctx context.Context, req *authv1.ChangePasswordRequest) (*authv1.ChangePasswordResponse, error) {
	sess, _ := SessionFrom(ctx)
	current, err := passwordHash(ctx, s.q, sess.User.ID)
	if err != nil {
		return nil, err
	}
	if current == "" {
		if err := RequireRecent(ctx); err != nil {
			return nil, err
		}
	} else {
		ok, err := s.checkOwnPassword(sess.User.ID, current, req.GetCurrentPassword())
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, rpc.Invalid("current password is incorrect")
		}
	}
	if err := ValidatePassword(req.GetNewPassword()); err != nil {
		return nil, rpc.Invalid("%s", err)
	}
	hash, err := HashPassword(req.GetNewPassword())
	if err != nil {
		return nil, rpc.Internal(err, "hash password")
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
	if now, err := passwordHash(ctx, q, user.ID); err != nil {
		return nil, err
	} else if now != current {
		return nil, connect.NewError(connect.CodeAborted, errors.New("your password was just changed; try again"))
	}
	if err := q.SetPassword(ctx, db.SetPasswordParams{UserID: user.ID, Hash: hash}); err != nil {
		return nil, rpc.Internal(err, "set password")
	}
	cookie, err := s.opts().Cookies.replaceSessions(ctx, q, sess)
	if err != nil {
		return nil, rpc.Internal(err, "replace sessions")
	}
	if blocked, wait := s.profileLimit.attempt("password " + user.ID.String()); blocked {
		return nil, tooMany("password changes", wait)
	}
	if err := recordOwn(ctx, q, user, auditPassword, nil); err != nil {
		return nil, rpc.Internal(err, "record change")
	}
	if err := q.DeleteEmailCode(ctx, db.DeleteEmailCodeParams{UserID: sess.User.ID, Purpose: purposeReset}); err != nil {
		return nil, rpc.Internal(err, "delete reset code")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	setCookie(ctx, cookie)
	s.notifyPassword(ctx, user)
	return &authv1.ChangePasswordResponse{}, nil
}
