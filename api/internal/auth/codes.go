package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

const (
	codeTTL      = 10 * time.Minute
	codeCooldown = time.Minute
	// slowCooldown is how far apart codes are once an inbox has had many. It's
	// short enough that the last one still works when the next is sent, so
	// someone who asks for them all day can't keep the account's owner from
	// having one.
	slowCooldown = codeTTL / 2
	// codeLetters leaves out I, L, O, and U, which are easy to misread. A code
	// has 40 random bits, so guesses don't have to use it up, which would let
	// anyone keep its owner from using it.
	codeLetters = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	codeLength  = 8
	// wrongCodeTime hides how long it took to find out that a code is wrong,
	// which is longer when there is an account.
	wrongCodeTime = 100 * time.Millisecond

	purposeVerify = "verify_email"
	purposeReset  = "reset_password"
	purposeSignIn = "sign_in"
)

var (
	errBadCode  = connect.NewError(connect.CodeInvalidArgument, errors.New("that code is wrong or has expired. Check the newest email, or send a new code"))
	errCooldown = connect.NewError(connect.CodeResourceExhausted, errors.New("we just sent one. Check your email, or wait a minute to send another"))
	errNoEmail  = connect.NewError(connect.CodeFailedPrecondition, errors.New("this site can't send email right now. Ask an admin for help"))
)

func newCode() string {
	code := make([]byte, codeLength)
	// Never fails: Go ends the program if the system has no randomness.
	_, _ = rand.Read(code)
	for i, b := range code {
		code[i] = codeLetters[int(b)%len(codeLetters)]
	}
	return string(code)
}

// hashCode needs a key, since anyone with a copy of the database could try every
// code against a plain hash.
func (s *Service) hashCode(userID uuid.UUID, purpose, code string) []byte {
	key := s.opts().CodeKey
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte(purpose + ":" + userID.String() + ":" + code))
	return mac.Sum(nil)
}

// normalizeCode accepts a code typed in lowercase, with spaces or a dash, or
// with a letter that codes don't have because it looks like another.
func normalizeCode(code string) (string, bool) {
	code = strings.NewReplacer(" ", "", "-", "", "O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(code))
	if len(code) != codeLength || strings.Trim(code, codeLetters) != "" {
		return "", false
	}
	return code, true
}

// verifyTarget is the address a verification code goes to, or "" when there
// is nothing to verify.
func verifyTarget(u db.User) string {
	switch {
	case u.PendingEmail.Valid:
		return u.PendingEmail.String
	case !u.EmailVerifiedAt.Valid:
		return u.Email
	}
	return ""
}

// origin is where and when a code was asked for, shown in the email.
type origin struct {
	device, ip string
	at         time.Time
	admin      bool
}

func (s *Service) origin(ctx context.Context) origin {
	var ua string
	if info, ok := connect.CallInfoForHandlerContext(ctx); ok {
		ua = info.RequestHeader().Get("User-Agent")
	}
	return origin{device: describeDevice(ua), ip: s.clientIP(ctx), at: time.Now().UTC()}
}

// sendCode issues a code and emails it to the address. The caller commits q's
// transaction, so a failed send leaves no code behind. Without resend, a live
// code is kept and nothing is sent.
func (s *Service) sendCode(ctx context.Context, q *db.Queries, u db.User, to, purpose string, resend bool, from origin) error {
	send, err := s.issueCode(ctx, q, u, to, purpose, resend, from)
	if err != nil || send == nil {
		return err
	}
	return send(ctx)
}

// issueCode is sendCode without sending, which the function it returns does.
// That one is nil if there's nothing to send.
func (s *Service) issueCode(ctx context.Context, q *db.Queries, u db.User, to, purpose string, resend bool, from origin) (send func(context.Context) error, err error) {
	if s.opts().Mailer == nil {
		return nil, errNoEmail
	}
	limits, cooldown := s.sendLimits(u.ID, to, purpose, from)
	code := newCode()
	_, err = q.IssueEmailCode(ctx, db.IssueEmailCodeParams{
		UserID:          u.ID,
		Purpose:         purpose,
		Email:           to,
		CodeHash:        s.hashCode(u.ID, purpose, code),
		TtlSeconds:      int32(codeTTL.Seconds()),
		CooldownSeconds: int32(cooldown.Seconds()),
		KeepLive:        !resend,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if resend {
			return nil, errCooldown
		}
		return nil, nil
	}
	if err != nil {
		return nil, rpc.Internal(err, "issue code")
	}

	if blocked, wait := attemptAll(limits...); blocked {
		return nil, tooMany("emails", wait)
	}

	data := email.Code{
		Code:     code[:codeLength/2] + "-" + code[codeLength/2:],
		Minutes:  int(codeTTL.Minutes()),
		Device:   from.device,
		IP:       from.ip,
		Time:     from.at.Format(email.TimeFormat),
		Team:     s.opts().TeamName,
		Year:     from.at.Year(),
		Email:    to,
		Username: u.Username,
	}
	render := email.VerifyEmail
	switch purpose {
	case purposeReset:
		render = email.ResetPassword
	case purposeSignIn:
		render = email.SignInCode
	}
	msg, err := render(to, data)
	if err != nil {
		return nil, rpc.Internal(err, "render email")
	}
	return func(ctx context.Context) error {
		if err := s.opts().Mailer.Send(ctx, msg); err != nil {
			for _, l := range limits {
				l.forgive(l.key)
			}
			slog.Error("send email", "purpose", purpose, "err", err)
			return connect.NewError(connect.CodeAborted, errors.New("the email didn't go out because of a problem on our end. Try again in a minute"))
		}
		return nil
	}, nil
}

// sendLimits are apart for each purpose, so using up one leaves the other ways
// in. Strangers can ask for codes to sign in and to reset a password, so those
// count against whoever asked, never hold back an admin, and only slow down
// once the inbox has had many.
func (s *Service) sendLimits(account uuid.UUID, to, purpose string, from origin) (limits []limit, cooldown time.Duration) {
	key := purpose + " " + account.String()
	if from.admin {
		return []limit{{s.sendLimit, key + " admin"}}, codeCooldown
	}
	ip, inbox := limitKey(from.ip), limit{s.inboxLimit, purpose + " " + to}
	limits = []limit{{s.mailLimit, ip}}
	if purpose == purposeVerify {
		return append(limits, limit{s.sendLimit, key}, inbox), codeCooldown
	}
	limits = append(limits, limit{s.sendLimit, key + " " + ip})
	if blocked, _ := inbox.blocked(inbox.key); blocked {
		return limits, slowCooldown
	}
	return append(limits, inbox), codeCooldown
}

// checkCode uses up the code if it matches, unless keep is set, and returns
// the address it was sent to. The caller limits guesses.
func (s *Service) checkCode(ctx context.Context, q *db.Queries, userID uuid.UUID, purpose, code string, keep bool) (sentTo string, ok bool, err error) {
	row, err := q.LockEmailCode(ctx, db.LockEmailCodeParams{UserID: userID, Purpose: purpose})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("load code: %w", err)
	}
	if subtle.ConstantTimeCompare(row.CodeHash, s.hashCode(userID, purpose, code)) != 1 || row.Expired {
		return "", false, nil
	}
	if keep {
		return row.Email, true, nil
	}
	return row.Email, true, q.DeleteEmailCode(ctx, db.DeleteEmailCodeParams{UserID: userID, Purpose: purpose})
}

// SendPasswordReset emails u a password reset code on an admin's behalf. It
// is sent with q, so a failed send rolls back with the caller's transaction.
func (s *Service) SendPasswordReset(ctx context.Context, q *db.Queries, u db.User) error {
	from := s.origin(ctx)
	from.admin = true
	return s.sendCode(ctx, q, u, u.Email, purposeReset, true, from)
}

func (s *Service) SendVerificationCode(ctx context.Context, req *authv1.SendVerificationCodeRequest) (*authv1.SendVerificationCodeResponse, error) {
	sess, _ := SessionFrom(ctx)
	to := verifyTarget(sess.User)
	if to == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("your email is already verified"))
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.sendCode(ctx, s.q.WithTx(tx), sess.User, to, purposeVerify, req.GetResend(), s.origin(ctx)); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	return &authv1.SendVerificationCodeResponse{}, nil
}

func (s *Service) VerifyEmail(ctx context.Context, req *authv1.VerifyEmailRequest) (*authv1.VerifyEmailResponse, error) {
	code, ok := normalizeCode(req.GetCode())
	if !ok {
		return nil, errBadCode
	}
	guess := "verify " + CallerID(ctx).String()
	if blocked, wait := s.codeFailLimit.attempt(guess); blocked {
		return nil, tooMany("wrong codes", wait)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	before, err := lockCaller(ctx, q)
	if err != nil {
		return nil, err
	}
	sentTo, ok, err := s.checkCode(ctx, q, before.ID, purposeVerify, code, false)
	if err != nil {
		return nil, rpc.Internal(err, "check code")
	}
	// A code sent to an earlier pending email can't verify a later one.
	if !ok || sentTo != verifyTarget(before) {
		return nil, errBadCode
	}
	s.codeFailLimit.forgive(guess)
	user, err := q.VerifyUserEmail(ctx, db.VerifyUserEmailParams{ID: before.ID, Email: sentTo})
	if err != nil {
		if dup := DuplicateError(err); dup != nil {
			return nil, dup
		}
		return nil, rpc.Internal(err, "verify email")
	}
	details := map[string]any{"email": user.Email}
	if user.Email != before.Email {
		details["replaces"] = before.Email
	}
	if err := recordOwn(ctx, q, user, auditVerifyEmail, details); err != nil {
		return nil, rpc.Internal(err, "record change")
	}
	out, err := ToProto(ctx, q, user)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	if user.Email != before.Email {
		s.notifyEmail(ctx, before, user)
	}
	return &authv1.VerifyEmailResponse{User: out}, nil
}

func (s *Service) RequestPasswordReset(ctx context.Context, req *authv1.RequestPasswordResetRequest) (*authv1.RequestPasswordResetResponse, error) {
	if err := s.requestCode(ctx, req.GetLogin(), purposeReset); err != nil {
		return nil, err
	}
	return &authv1.RequestPasswordResetResponse{}, nil
}

func (s *Service) ResetPassword(ctx context.Context, req *authv1.ResetPasswordRequest) (*authv1.ResetPasswordResponse, error) {
	// Checked first so a weak password doesn't use up a guess.
	if err := ValidatePassword(req.GetNewPassword()); err != nil {
		return nil, rpc.Invalid("%s", err)
	}
	if err := s.countGuess(ctx); err != nil {
		return nil, err
	}
	// Hashed before looking up the account, which takes long enough that
	// skipping it for unknown accounts would give them away.
	hash, err := HashPassword(req.GetNewPassword())
	if err != nil {
		return nil, rpc.Internal(err, "hash password")
	}
	user, out, err := s.redeemCode(ctx, req.GetLogin(), req.GetCode(), purposeReset, func(q *db.Queries, u db.User) error {
		if err := q.SetPassword(ctx, db.SetPasswordParams{UserID: u.ID, Hash: hash}); err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if err := q.DeleteUserSessions(ctx, u.ID); err != nil {
			return fmt.Errorf("delete sessions: %w", err)
		}
		return recordOwn(ctx, q, u, auditPassword, map[string]any{"with": "an emailed code"})
	})
	if err != nil {
		return nil, err
	}
	setCookie(ctx, s.opts().Cookies.LastLogin(MethodPassword))
	s.notifyPassword(ctx, user)
	return &authv1.ResetPasswordResponse{User: out}, nil
}

// CheckResetCode lets the reset form confirm the code before asking for a new
// password. The code stays valid for ResetPassword.
func (s *Service) CheckResetCode(ctx context.Context, req *authv1.CheckResetCodeRequest) (*authv1.CheckResetCodeResponse, error) {
	if err := s.countGuess(ctx); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := s.matchCode(ctx, tx, req.GetLogin(), req.GetCode(), purposeReset, true); err != nil {
		return nil, err
	}
	return &authv1.CheckResetCodeResponse{}, nil
}

func (s *Service) RequestSignInCode(ctx context.Context, req *authv1.RequestSignInCodeRequest) (*authv1.RequestSignInCodeResponse, error) {
	if err := s.requestCode(ctx, req.GetLogin(), purposeSignIn); err != nil {
		return nil, err
	}
	return &authv1.RequestSignInCodeResponse{}, nil
}

func (s *Service) SignInWithCode(ctx context.Context, req *authv1.SignInWithCodeRequest) (*authv1.SignInWithCodeResponse, error) {
	if err := s.countGuess(ctx); err != nil {
		return nil, err
	}
	_, out, err := s.redeemCode(ctx, req.GetLogin(), req.GetCode(), purposeSignIn, nil)
	if err != nil {
		return nil, err
	}
	setCookie(ctx, s.opts().Cookies.LastLogin(MethodCode))
	return &authv1.SignInWithCodeResponse{User: out}, nil
}

// requestCode emails a password reset or sign-in code to the account. It
// responds the same whether or not the account exists, and sends in the
// background so the response time doesn't say either.
func (s *Service) requestCode(ctx context.Context, login, purpose string) error {
	if s.opts().Mailer == nil {
		return errNoEmail
	}
	if blocked, wait := s.requestLimit.attempt(limitKey(s.clientIP(ctx))); blocked {
		return tooMany("code requests", wait)
	}

	user, err := s.q.GetUserByLogin(ctx, normalizeLogin(login))
	if errors.Is(err, pgx.ErrNoRows) || err == nil && user.Disabled {
		return nil
	}
	if err != nil {
		return rpc.Internal(err, "load user")
	}
	from := s.origin(ctx)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	go func() {
		defer cancel()
		err := s.sendAlone(ctx, user, purpose, from)
		// Hitting a limit here is expected from someone spamming the form.
		if err != nil && connect.CodeOf(err) != connect.CodeResourceExhausted {
			slog.Error("send code", "purpose", purpose, "err", err)
		}
	}()
	return nil
}

// sendAlone sends after committing. The code's row would be locked until then,
// and someone guessing at it could tell from the wait that the account exists.
func (s *Service) sendAlone(ctx context.Context, user db.User, purpose string, from origin) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	send, err := s.issueCode(ctx, s.q.WithTx(tx), user, user.Email, purpose, true, from)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if err := send(ctx); err != nil {
		// Without this they'd have to wait to ask for another.
		return errors.Join(err, s.q.DeleteEmailCode(context.WithoutCancel(ctx), db.DeleteEmailCodeParams{UserID: user.ID, Purpose: purpose}))
	}
	return nil
}

// redeemCode checks a code sent by requestCode and signs the account in,
// running then first in the same transaction.
func (s *Service) redeemCode(ctx context.Context, login, rawCode, purpose string, then func(q *db.Queries, u db.User) error) (db.User, *authv1.User, error) {
	fail := func(err error, doing string) (db.User, *authv1.User, error) {
		return db.User{}, nil, rpc.Internal(err, doing)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fail(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	user, err := s.matchCode(ctx, tx, login, rawCode, purpose, false)
	if err != nil {
		return db.User{}, nil, err
	}
	q := s.q.WithTx(tx)
	if !user.EmailVerifiedAt.Valid {
		// Whoever signed up may not have been the email's owner, so they can't
		// keep a way in now that the owner is here.
		if err := dropSignIns(ctx, q, user.ID); err != nil {
			return fail(err, "drop sign-ins")
		}
		if err := recordOwn(ctx, q, user, auditVerifyEmail, map[string]any{"email": user.Email, "other sign-ins removed": true}); err != nil {
			return fail(err, "record change")
		}
	}
	if then != nil {
		if err := then(q, user); err != nil {
			return fail(err, "use code")
		}
	}
	// The code proves the email is theirs.
	if user, err = q.MarkEmailVerified(ctx, db.MarkEmailVerifiedParams{ID: user.ID, Email: user.Email}); err != nil {
		return fail(err, "verify email")
	}
	cookie, err := s.opts().Cookies.StartSession(ctx, q, user.ID, MethodCode)
	if err != nil {
		return fail(err, "start session")
	}
	out, err := ToProto(ctx, q, user)
	if err != nil {
		return db.User{}, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(err, "commit")
	}
	s.guessLimit.clear(normalizeLogin(login) + " " + limitKey(s.clientIP(ctx)))
	setCookie(ctx, cookie)
	return user, out, nil
}

// dropSignIns removes every way into an account.
func dropSignIns(ctx context.Context, q *db.Queries, id uuid.UUID) error {
	if err := q.DeletePassword(ctx, id); err != nil {
		return fmt.Errorf("delete password: %w", err)
	}
	if err := q.DeleteUserIdentities(ctx, id); err != nil {
		return fmt.Errorf("delete identities: %w", err)
	}
	if err := q.DeleteUserPasskeys(ctx, id); err != nil {
		return fmt.Errorf("delete passkeys: %w", err)
	}
	if err := q.DeleteUserSessions(ctx, id); err != nil {
		return fmt.Errorf("delete sessions: %w", err)
	}
	return nil
}

// matchCode finds and locks the account a code sent by requestCode belongs to.
// Every failure looks the same and takes as long, so it can't tell anyone
// whether the account exists. keep leaves a right code to be used later. The caller has counted the guess,
// which this takes back if it was right.
func (s *Service) matchCode(ctx context.Context, tx pgx.Tx, login, rawCode, purpose string, keep bool) (db.User, error) {
	slowest := time.After(wrongCodeTime)
	fail := func() (db.User, error) {
		// Waiting with a connection would let a few guesses use them all up.
		_ = tx.Rollback(ctx)
		select {
		case <-slowest:
		case <-ctx.Done():
		}
		return db.User{}, errBadCode
	}
	q := s.q.WithTx(tx)
	code, ok := normalizeCode(rawCode)
	if !ok {
		return fail()
	}
	user, err := q.GetUserByLogin(ctx, normalizeLogin(login))
	if err == nil {
		user, err = q.LockUser(ctx, user.ID)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, rpc.Internal(err, "load user")
	}
	known := err == nil && !user.Disabled
	sentTo, ok, err := s.checkCode(ctx, q, user.ID, purpose, code, keep)
	if err != nil {
		return db.User{}, rpc.Internal(err, "check code")
	}
	if !known || !ok || sentTo != user.Email {
		return fail()
	}
	s.codeFailLimit.forgive(limitKey(s.clientIP(ctx)))
	return user, nil
}

func (s *Service) countGuess(ctx context.Context) error {
	if blocked, wait := s.codeFailLimit.attempt(limitKey(s.clientIP(ctx))); blocked {
		return tooMany("wrong codes", wait)
	}
	return nil
}

func tooMany(what string, wait time.Duration) error {
	left, unit := wait.Minutes(), "minute"
	if left > 90 {
		left, unit = wait.Hours(), "hour"
	}
	n := max(1, int(math.Ceil(left)))
	if n > 1 {
		unit += "s"
	}
	return connect.NewError(connect.CodeResourceExhausted,
		fmt.Errorf("there were too many %s. Try again in %d %s", what, n, unit))
}

// describeDevice names the browser and OS in a User-Agent, such as "Firefox
// on macOS".
func describeDevice(ua string) string {
	has := func(s ...string) bool {
		for _, v := range s {
			if strings.Contains(ua, v) {
				return true
			}
		}
		return false
	}
	var browser, os string
	// Order matters: Edge and Opera also claim Chrome, and Chrome claims Safari.
	switch {
	case has("Edg/", "EdgA/", "EdgiOS/"):
		browser = "Edge"
	case has("OPR/"):
		browser = "Opera"
	case has("Firefox/", "FxiOS/"):
		browser = "Firefox"
	case has("Chrome/", "CriOS/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	// iOS claims Mac OS X, and Android claims Linux.
	switch {
	case has("iPhone", "iPad"):
		os = "iOS"
	case has("Android"):
		os = "Android"
	case has("Windows"):
		os = "Windows"
	case has("CrOS"):
		os = "ChromeOS"
	case has("Macintosh", "Mac OS X"):
		os = "macOS"
	case has("Linux"):
		os = "Linux"
	}
	switch {
	case browser != "" && os != "":
		return browser + " on " + os
	case browser != "":
		return browser
	case os != "":
		return os
	}
	return "Unknown device"
}
