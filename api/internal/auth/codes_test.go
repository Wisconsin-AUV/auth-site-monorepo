package auth

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
)

type inbox chan email.Message

func (b inbox) Send(_ context.Context, m email.Message) error {
	b <- m
	return nil
}

// code waits for the next email and returns the code its subject leads with.
func (b inbox) code(t *testing.T, to string) string {
	t.Helper()
	select {
	case m := <-b:
		if m.To != to {
			t.Fatalf("email went to %s, want %s", m.To, to)
		}
		return strings.Fields(m.Subject)[0]
	case <-time.After(5 * time.Second):
		t.Fatal("no email sent")
		return ""
	}
}

func (b inbox) empty(t *testing.T) {
	t.Helper()
	select {
	case m := <-b:
		t.Fatalf("unexpected email to %s", m.To)
	case <-time.After(100 * time.Millisecond):
	}
}

// otherCode is a well-formed code that isn't code.
func otherCode(code string) string {
	if code == "00000000" {
		return "11111111"
	}
	return "00000000"
}

func testService(t *testing.T) (*Service, inbox) {
	t.Helper()
	url := os.Getenv("AUTH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	mail := make(inbox, 10)
	return NewService(pool, func() Options { return Options{RequireVerifiedEmail: true, Mailer: mail} }), mail
}

func testUser(t *testing.T, s *Service, verified bool) db.User {
	t.Helper()
	name := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	u, err := s.q.CreateUser(t.Context(), db.CreateUserParams{
		Name: name, Username: name, Email: name + "@wisc.edu",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.q.DeleteUser(context.Background(), u.ID) })
	if verified {
		if u, err = s.q.MarkEmailVerified(t.Context(), db.MarkEmailVerifiedParams{ID: u.ID, Email: u.Email}); err != nil {
			t.Fatal(err)
		}
	}
	return u
}

// sessionCtx is a call from someone who has just signed in.
func sessionCtx(t *testing.T, s *Service, id uuid.UUID) context.Context {
	t.Helper()
	cookie, err := Cookies{}.StartSession(t.Context(), s.q, id, MethodPassword)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := LookupSessions(s.q)(t.Context(), hashToken(cookie.Value))
	if err != nil {
		t.Fatal(err)
	}
	return withSession(t.Context(), sess)
}

func wantCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != code {
		t.Fatalf("err = %v, want %v", err, code)
	}
}

func TestVerifyEmail(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, false)
	ctx := sessionCtx(t, s, u.ID)

	if _, err := s.SendVerificationCode(ctx, &authv1.SendVerificationCodeRequest{}); err != nil {
		t.Fatal(err)
	}
	code := mail.code(t, u.Email)

	// Opening the page again keeps the code that is already in the inbox.
	if _, err := s.SendVerificationCode(ctx, &authv1.SendVerificationCodeRequest{}); err != nil {
		t.Fatal(err)
	}
	mail.empty(t)
	_, err := s.SendVerificationCode(ctx, &authv1.SendVerificationCodeRequest{Resend: true})
	wantCode(t, err, connect.CodeResourceExhausted)

	res, err := s.VerifyEmail(ctx, &authv1.VerifyEmailRequest{Code: code[:3] + " " + code[3:]})
	if err != nil {
		t.Fatal(err)
	}
	if !res.GetUser().GetEmailVerified() {
		t.Error("email not verified")
	}
	_, err = s.VerifyEmail(ctx, &authv1.VerifyEmailRequest{Code: code})
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestWrongCodesDontUseUpTheCode(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, false)
	ctx := sessionCtx(t, s, u.ID)
	if _, err := s.SendVerificationCode(ctx, &authv1.SendVerificationCodeRequest{}); err != nil {
		t.Fatal(err)
	}
	code := mail.code(t, u.Email)
	s.codeFailLimit = newFailureLimiter(10, time.Minute)

	guess := func(code string) error {
		_, err := s.VerifyEmail(ctx, &authv1.VerifyEmailRequest{Code: code})
		return err
	}
	for range 10 {
		wantCode(t, guess(otherCode(code)), connect.CodeInvalidArgument)
	}
	wantCode(t, guess(code), connect.CodeResourceExhausted)
	s.codeFailLimit = newFailureLimiter(10, time.Minute)
	if err := guess(code); err != nil {
		t.Error(err)
	}
}

func TestCodesCanBeTypedLoosely(t *testing.T) {
	for typed, want := range map[string]string{
		"7KM4XQ2D": "7KM4XQ2D", "7km4 -xq2d": "7KM4XQ2D", "OIL4XQ2D": "0114XQ2D",
		"7KM4XQ2": "", "7KM4XQ2DD": "", "7KM4XQ2U": "", "7KM4XQ2é": "",
	} {
		if got, ok := normalizeCode(typed); got != want || ok != (want != "") {
			t.Errorf("%q: got %q, %v", typed, got, ok)
		}
	}
	for range 100 {
		if code := newCode(); len(code) != codeLength || strings.Trim(code, codeLetters) != "" {
			t.Fatalf("code = %q", code)
		}
	}
}

func TestChangeVerifiedEmail(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, true)
	ctx := sessionCtx(t, s, u.ID)
	next := "new-" + u.Email

	res, err := s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: next})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetUser().GetEmail() != u.Email || res.GetUser().GetPendingEmail() != next {
		t.Fatalf("email = %q, pending = %q", res.GetUser().GetEmail(), res.GetUser().GetPendingEmail())
	}
	code := mail.code(t, next)

	ctx = sessionCtx(t, s, u.ID)
	verified, err := s.VerifyEmail(ctx, &authv1.VerifyEmailRequest{Code: code})
	if err != nil {
		t.Fatal(err)
	}
	if verified.GetUser().GetEmail() != next || verified.GetUser().GetPendingEmail() != "" {
		t.Errorf("email = %q, pending = %q", verified.GetUser().GetEmail(), verified.GetUser().GetPendingEmail())
	}
}

func TestEmailChangeCodeOnlyVerifiesItsAddress(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, true)
	ctx := sessionCtx(t, s, u.ID)
	first := "first-" + u.Email
	if _, err := s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: first}); err != nil {
		t.Fatal(err)
	}
	code := mail.code(t, first)

	// Pending moves on without a new code, as if the account changed it some
	// other way. The old code must not verify the new address.
	if _, err := s.q.SetPendingEmail(t.Context(), db.SetPendingEmailParams{ID: u.ID, PendingEmail: text("second-" + u.Email)}); err != nil {
		t.Fatal(err)
	}
	_, err := s.VerifyEmail(sessionCtx(t, s, u.ID), &authv1.VerifyEmailRequest{Code: code})
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestResetPassword(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, false)

	if _, err := s.RequestPasswordReset(t.Context(), &authv1.RequestPasswordResetRequest{Login: "nobody-" + u.Username}); err != nil {
		t.Fatal(err)
	}
	mail.empty(t)

	if _, err := s.RequestPasswordReset(t.Context(), &authv1.RequestPasswordResetRequest{Login: u.Username}); err != nil {
		t.Fatal(err)
	}
	code := mail.code(t, u.Email)

	_, err := s.CheckResetCode(t.Context(), &authv1.CheckResetCodeRequest{Login: u.Username, Code: otherCode(code)})
	wantCode(t, err, connect.CodeInvalidArgument)
	// Checking a right code leaves it for the reset itself.
	if _, err := s.CheckResetCode(t.Context(), &authv1.CheckResetCodeRequest{Login: u.Username, Code: code}); err != nil {
		t.Fatal(err)
	}

	const password = "Correct-horse-9"
	_, err = s.ResetPassword(t.Context(), &authv1.ResetPasswordRequest{Login: u.Email, Code: otherCode(code), NewPassword: password})
	wantCode(t, err, connect.CodeInvalidArgument)
	res, err := s.ResetPassword(t.Context(), &authv1.ResetPasswordRequest{Login: u.Email, Code: code, NewPassword: password})
	if err != nil {
		t.Fatal(err)
	}
	if !res.GetUser().GetHasPassword() || !res.GetUser().GetEmailVerified() {
		t.Errorf("user = %v", res.GetUser())
	}
	hash, err := s.q.GetPasswordHash(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := CheckPassword(hash, password); err != nil || !ok {
		t.Error("password not set")
	}
}

func TestSignInWithCode(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, false)

	if _, err := s.RequestSignInCode(t.Context(), &authv1.RequestSignInCodeRequest{Login: u.Email}); err != nil {
		t.Fatal(err)
	}
	code := mail.code(t, u.Email)
	// A second request within the cooldown answers the same and sends nothing.
	if _, err := s.RequestSignInCode(t.Context(), &authv1.RequestSignInCodeRequest{Login: u.Email}); err != nil {
		t.Fatal(err)
	}
	mail.empty(t)

	res, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Username, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	if res.GetUser().GetId() != u.ID.String() || !res.GetUser().GetEmailVerified() {
		t.Errorf("user = %v", res.GetUser())
	}
	_, err = s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Username, Code: code})
	wantCode(t, err, connect.CodeInvalidArgument)
}

// Someone can sign up with an email that isn't theirs, then wait for its owner.
func TestEmailOwnerTakesOverAnUnverifiedAccount(t *testing.T) {
	s, mail := testService(t)
	const password = "Correct-Horse-9"
	u := testUser(t, s, false)
	setPassword(t, s, u, password)
	squatter, err := Cookies{}.StartSession(t.Context(), s.q, u.ID, MethodPassword)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.RequestSignInCode(t.Context(), &authv1.RequestSignInCodeRequest{Login: u.Email}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Email, Code: mail.code(t, u.Email)}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := (Cookies{}).RequestSession(t.Context(), s.q, http.Header{"Cookie": {squatter.String()}}); ok || err != nil {
		t.Errorf("their session still works: %v, %v", ok, err)
	}
	_, err = s.Login(t.Context(), &authv1.LoginRequest{Login: u.Email, Password: password})
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestCodesDontRevealAccounts(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, true)
	missing := "nobody-" + u.Username

	for _, login := range []string{u.Username, missing} {
		if _, err := s.RequestSignInCode(t.Context(), &authv1.RequestSignInCodeRequest{Login: login}); err != nil {
			t.Errorf("request for %s: %v", login, err)
		}
	}
	code := mail.code(t, u.Email)
	mail.empty(t)

	_, wrong := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Username, Code: otherCode(code)})
	_, unknown := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: missing, Code: code})
	if wrong == nil || unknown == nil || wrong.Error() != unknown.Error() {
		t.Errorf("wrong code: %v, unknown account: %v", wrong, unknown)
	}
}

func TestWrongCodesLockOutTheClient(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, true)
	if _, err := s.RequestSignInCode(t.Context(), &authv1.RequestSignInCodeRequest{Login: u.Username}); err != nil {
		t.Fatal(err)
	}
	code := mail.code(t, u.Email)

	s.codeFailLimit = newFailureLimiter(10, time.Minute)
	// Guessing across made-up accounts counts the same as guessing one.
	for i := range 10 {
		_, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: fmt.Sprintf("nobody%d", i), Code: code})
		wantCode(t, err, connect.CodeInvalidArgument)
	}
	_, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Username, Code: code})
	wantCode(t, err, connect.CodeResourceExhausted)
}

func TestDescribeDevice(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:131.0) Gecko/20100101 Firefox/131.0":                                                    "Firefox on macOS",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1": "Safari on iOS",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/129.0.0.0 Mobile Safari/537.36":                   "Chrome on Android",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/129.0.0.0 Safari/537.36 Edg/129.0.0.0":           "Edge on Windows",
		"": "Unknown device",
	} {
		if got := describeDevice(ua); got != want {
			t.Errorf("describeDevice(%q) = %q, want %q", ua, got, want)
		}
	}
}

func TestCopiedDatabaseDoesntRevealCodes(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, true)
	if _, err := s.RequestPasswordReset(t.Context(), &authv1.RequestPasswordResetRequest{Login: u.Email}); err != nil {
		t.Fatal(err)
	}
	code := mail.code(t, u.Email)
	// The same database behind another key, which is what someone with only a
	// copy of it has to guess with.
	opts := s.opts()
	opts.CodeKey = [32]byte{1}
	copied := NewService(s.pool, func() Options { return opts })
	reset := &authv1.ResetPasswordRequest{Login: u.Email, Code: code, NewPassword: "Correct-Horse-9"}
	if _, err := copied.ResetPassword(t.Context(), reset); err == nil {
		t.Error("the code matched without its key")
	}
	if _, err := s.ResetPassword(t.Context(), reset); err != nil {
		t.Error(err)
	}
}
