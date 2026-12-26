package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
)

// mailbox keeps every email, unlike inbox, which blocks when it is full.
type mailbox struct {
	mu  sync.Mutex
	got map[string][]email.Message
}

func (m *mailbox) Send(_ context.Context, msg email.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.got[msg.To] = append(m.got[msg.To], msg)
	return nil
}

func (m *mailbox) count(to string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.got[to])
}

// from calls s over HTTP from an address.
func (m *mailbox) last(to string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Fields(m.got[to][len(m.got[to])-1].Subject)[0]
}

func from(t *testing.T, s *Service, ip string) authv1connect.AuthServiceClient {
	t.Helper()
	opts := s.opts
	s.opts = func() Options {
		o := opts()
		o.ClientIPHeader = "X-Client-IP"
		return o
	}
	path, h := authv1connect.NewAuthServiceHandler(s, connect.WithInterceptors(NewInterceptor(LookupSessions(s.q), Cookies{})))
	mux := http.NewServeMux()
	mux.Handle(path, h)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Client-IP", ip)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return authv1connect.NewAuthServiceClient(srv.Client(), srv.URL)
}

// A sign-in code proves the email it was sent to, and not one the account
// changes to while the code is being checked.
func TestCodeCantVerifyAnotherEmail(t *testing.T) {
	s, mail := testService(t)
	for range 20 {
		u := testUser(t, s, false)
		ctx := sessionCtx(t, s, u.ID)
		if err := s.sendAlone(t.Context(), u, purposeSignIn, origin{}); err != nil {
			t.Fatal(err)
		}
		code, victims := mail.code(t, u.Email), "v-"+u.Email
		var wg sync.WaitGroup
		wg.Go(func() {
			_, _ = s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Username, Code: code})
		})
		wg.Go(func() {
			_, _ = s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: victims})
		})
		wg.Wait()
		for len(mail) > 0 {
			<-mail
		}
		now, err := s.q.GetUser(t.Context(), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		if now.Email == victims && now.EmailVerifiedAt.Valid {
			t.Fatal("someone else's email was marked verified")
		}
	}
}

// Requests that need a second connection while holding one would all wait for
// each other.
func TestManyCodeChecksDontUseUpTheDatabase(t *testing.T) {
	s, _ := testService(t)
	cfg := s.pool.Config()
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s = NewService(pool, s.opts)
	s.codeFailLimit = newFailureLimiter(1000, time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			_, err := s.CheckResetCode(ctx, &authv1.CheckResetCodeRequest{Login: fmt.Sprint("nobody", i), Code: "12345678"})
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
	if took := time.Since(start); took > 10*wrongCodeTime {
		t.Errorf("took %v, so guesses wait while holding a connection", took)
	}
}

func TestParallelGuessesAreLimited(t *testing.T) {
	s, _ := testService(t)
	u := testUser(t, s, true)
	setPassword(t, s, u, goodPassword)
	var mu sync.Mutex
	checked := 0
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			_, err := s.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: fmt.Sprint("Wrong-Horse-", i)})
			if connect.CodeOf(err) == connect.CodeUnauthenticated {
				mu.Lock()
				defer mu.Unlock()
				checked++
			}
		})
	}
	wg.Wait()
	if checked != 5 {
		t.Errorf("%d guesses were checked, want 5", checked)
	}
}

// Anyone can fail to sign in as someone else and ask for codes for them.
func TestStrangerCantLockSomeoneOut(t *testing.T) {
	s, _ := testService(t)
	mail := &mailbox{got: map[string][]email.Message{}}
	s.opts = func() Options { return Options{Mailer: mail} }
	u := testUser(t, s, true)
	setPassword(t, s, u, goodPassword)
	stranger, owner := from(t, s, "203.0.113.9"), from(t, s, "2001:db8::1")
	for range 40 {
		_, _ = stranger.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: "Wrong-Horse-9"})
	}
	_, err := stranger.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: goodPassword})
	wantCode(t, err, connect.CodeResourceExhausted)
	if _, err := owner.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: goodPassword}); err != nil {
		t.Errorf("owner: %v", err)
	}

	ask := func(ip string) error {
		if err := s.q.DeleteUserEmailCodes(t.Context(), u.ID); err != nil {
			t.Fatal(err)
		}
		return s.sendAlone(t.Context(), u, purposeReset, origin{ip: ip})
	}
	for range 5 {
		if err := ask("203.0.113.9"); err != nil {
			t.Fatal(err)
		}
	}
	wantCode(t, ask("203.0.113.9"), connect.CodeResourceExhausted)
	if err := ask("2001:db8::1"); err != nil {
		t.Errorf("owner: %v", err)
	}
	// Many strangers only slow codes down, and what they guess doesn't matter.
	for i := range 40 {
		err := ask(fmt.Sprintf("198.51.100.%d", i))
		if err != nil {
			t.Fatalf("ask %d: %v", i, err)
		}
		if i%8 == 0 {
			_, _ = from(t, s, fmt.Sprintf("198.51.100.%d", i)).CheckResetCode(t.Context(), &authv1.CheckResetCodeRequest{Login: u.Username, Code: "00000000"})
		}
	}
	sent := mail.count(u.Email)
	again := func(age string) error {
		if _, err := s.pool.Exec(t.Context(), `UPDATE email_codes SET created_at = now() - $2::interval WHERE user_id = $1`, u.ID, age); err != nil {
			t.Fatal(err)
		}
		return s.sendAlone(t.Context(), u, purposeReset, origin{ip: "192.0.2.1"})
	}
	wantCode(t, again("4 minutes"), connect.CodeResourceExhausted)
	if mail.count(u.Email) != sent {
		t.Error("sent another code too soon")
	}
	if err := again("5 minutes"); err != nil {
		t.Errorf("after the longer wait: %v", err)
	}
	if _, err := owner.CheckResetCode(t.Context(), &authv1.CheckResetCodeRequest{Login: u.Username, Code: mail.last(u.Email)}); err != nil {
		t.Errorf("owner's code: %v", err)
	}
	if err := s.q.DeleteUserEmailCodes(t.Context(), u.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SendPasswordReset(t.Context(), s.q, u); err != nil {
		t.Errorf("admin: %v", err)
	}
}

func TestNeighborsShareALimit(t *testing.T) {
	for ip, want := range map[string]string{
		"203.0.113.9":            "203.0.113.9",
		"::ffff:203.0.113.9":     "::ffff:203.0.113.9",
		"2001:db8:1:2:3:4:5:6":   "2001:db8:1:2::/64",
		"2001:db8:1:2::1":        "2001:db8:1:2::/64",
		"fe80::1%eth0":           "fe80::/64",
		"not an address":         "not an address",
		"":                       "",
		strings.Repeat("1", 300): strings.Repeat("1", 300),
	} {
		if got := limitKey(ip); got != want {
			t.Errorf("%q is limited as %q, want %q", ip, got, want)
		}
	}
}

func TestOldPasswordCantOutliveAChange(t *testing.T) {
	for name, change := range map[string]func(*Service, inbox, db.User) error{
		"change": func(s *Service, _ inbox, u db.User) error {
			_, err := s.ChangePassword(sessionCtx(t, s, u.ID), &authv1.ChangePasswordRequest{CurrentPassword: goodPassword, NewPassword: "Another-Horse-9"})
			return err
		},
		"reset": func(s *Service, mail inbox, u db.User) error {
			if err := s.sendAlone(t.Context(), u, purposeReset, origin{}); err != nil {
				return err
			}
			_, err := s.ResetPassword(t.Context(), &authv1.ResetPasswordRequest{Login: u.Email, Code: mail.code(t, u.Email), NewPassword: "Another-Horse-9"})
			return err
		},
	} {
		for range 5 {
			s, mail := testService(t)
			u := testUser(t, s, true)
			setPassword(t, s, u, goodPassword)
			stop := make(chan struct{})
			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					for {
						select {
						case <-stop:
							return
						default:
							_, _ = s.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: goodPassword})
						}
					}
				})
			}
			time.Sleep(50 * time.Millisecond)
			if err := change(s, mail, u); err != nil {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond)
			close(stop)
			wg.Wait()
			var sessions int
			if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions WHERE user_id = $1`, u.ID).Scan(&sessions); err != nil {
				t.Fatal(err)
			}
			if sessions != 1 {
				t.Errorf("%s: %d sessions, want only the one that made the change", name, sessions)
			}
		}
	}
}

// A call that was let in before the session ended.
func TestEndedSessionCantChangeTheAccount(t *testing.T) {
	s, _ := testService(t)
	u := testUser(t, s, true)
	ctx := sessionCtx(t, s, u.ID)
	if err := s.q.DeleteUserSessions(t.Context(), u.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.ChangePassword(ctx, &authv1.ChangePasswordRequest{NewPassword: goodPassword})
	wantCode(t, err, connect.CodeUnauthenticated)
	_, err = s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: "new-" + u.Email})
	wantCode(t, err, connect.CodeUnauthenticated)
}

// Someone with Slack can change their account's email to another person's.
func TestEmailOwnerDropsTheSquattersSlack(t *testing.T) {
	for _, arrives := range []string{"code", "slack"} {
		s, mail := testService(t)
		slack := NewSlack(s.pool, func() SlackConfig { return SlackConfig{TeamID: "T1"} }, Cookies{})
		u := testUser(t, s, false)
		squatter := slackIdentity{Sub: "U1" + u.Username, TeamID: "T1", Name: "Squatter", Email: "s-" + u.Email, EmailVerified: true}
		if err := linkSlack(t.Context(), s.q, u.ID, squatter.Sub); err != nil {
			t.Fatal(err)
		}
		if arrives == "code" {
			if err := s.sendAlone(t.Context(), u, purposeSignIn, origin{}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Email, Code: mail.code(t, u.Email)}); err != nil {
				t.Fatal(err)
			}
		} else if _, err := slack.signIn(t.Context(), slackIdentity{Sub: "U2" + u.Username, TeamID: "T1", Name: "Owner", Email: u.Email, EmailVerified: true}, ""); err != nil {
			t.Fatal(err)
		}
		cookie, err := slack.signIn(t.Context(), squatter, "")
		if err != nil {
			t.Fatal(err)
		}
		sess, err := LookupSessions(s.q)(t.Context(), hashToken(cookie.Value))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = s.q.DeleteUser(context.Background(), sess.User.ID) })
		if sess.User.ID == u.ID {
			t.Errorf("owner arrives by %s: the squatter's Slack still gets in", arrives)
		}
	}
}

func TestEmailsCantBeAimedAtOthers(t *testing.T) {
	s, _ := testService(t)
	mail := &mailbox{got: map[string][]email.Message{}}
	victim := "v-" + uuid.NewString()[:8] + "@wisc.edu"

	s.opts = func() Options { return Options{Mailer: mail} }
	u := testUser(t, s, false)
	for i := range 20 {
		to := victim
		if i%2 == 1 {
			to = u.Email
		}
		if _, err := s.UpdateProfile(sessionCtx(t, s, u.ID), &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: to}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if n := mail.count(victim) + mail.count(u.Email); n > 5 {
		t.Errorf("%d notices from one account", n)
	}

	s.opts = func() Options { return Options{Mailer: mail, RequireVerifiedEmail: true} }
	before := mail.count(victim)
	for range 30 {
		_ = s.sendAlone(t.Context(), db.User{ID: testUser(t, s, false).ID, Email: victim}, purposeVerify, origin{})
	}
	if n := mail.count(victim) - before; n != 10 {
		t.Errorf("%d codes to one inbox, want 10", n)
	}
}

func TestTakenEmailsCantBeListed(t *testing.T) {
	s, _ := testService(t)
	u, other := testUser(t, s, false), testUser(t, s, true)
	ctx := sessionCtx(t, s, u.ID)
	for i := range 11 {
		_, err := s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: other.Email})
		want := connect.CodeAlreadyExists
		if i == 10 {
			want = connect.CodeResourceExhausted
		}
		wantCode(t, err, want)
	}
}

func TestClosedSignUpDoesntHash(t *testing.T) {
	s, _ := testService(t)
	s.opts = func() Options { return Options{} }
	// Hashing waits for a place, so a refusal that comes anyway didn't hash.
	for range cap(hashing) {
		hashing <- struct{}{}
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.Register(t.Context(), &authv1.RegisterRequest{Name: "Cooper Flagg", Username: "cooper", Email: "cooper@wisc.edu", Password: goodPassword})
		done <- err
	}()
	select {
	case err := <-done:
		wantCode(t, err, connect.CodePermissionDenied)
	case <-time.After(3 * time.Second):
		t.Error("it hashed the password first")
	}
	for range cap(hashing) {
		<-hashing
	}
}

func TestBlockedAddressCantFillTheLimiter(t *testing.T) {
	s, _ := testService(t)
	c := from(t, s, "203.0.113.9")
	for i := range 200 {
		_, _ = c.Login(t.Context(), &authv1.LoginRequest{Login: fmt.Sprint("nobody", i), Password: "x"})
	}
	if n := len(s.guessLimit.entries); n > s.ipLimit.max {
		t.Errorf("%d usernames remembered", n)
	}
}

func TestManyProfileChangesAtOnceStayLimited(t *testing.T) {
	s, _ := testService(t)
	u, other := testUser(t, s, true), testUser(t, s, true)
	ctx := sessionCtx(t, s, u.ID)
	var told atomic.Int32
	var wg sync.WaitGroup
	for range 60 {
		wg.Go(func() {
			_, err := s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: u.Name, Username: other.Username, Email: u.Email})
			if connect.CodeOf(err) == connect.CodeAlreadyExists {
				told.Add(1)
			}
		})
	}
	wg.Wait()
	if n := told.Load(); n > 10 {
		t.Errorf("told %d times that a username is taken", n)
	}
}

// stuckMailer never gets an email out until it is closed.
type stuckMailer chan struct{}

func (m stuckMailer) Send(context.Context, email.Message) error {
	<-m
	return errors.New("mail is down")
}

func TestSendingACodeDoesntHoldUpAGuess(t *testing.T) {
	s, _ := testService(t)
	mail := make(stuckMailer)
	s.opts = func() Options { return Options{Mailer: mail} }
	u := testUser(t, s, true)
	codes := func() (n int) {
		t.Helper()
		if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM email_codes WHERE user_id = $1`, u.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sent := make(chan error)
	go func() { sent <- s.sendAlone(context.WithoutCancel(t.Context()), u, purposeSignIn, origin{}) }()
	for deadline := time.Now().Add(3 * time.Second); codes() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			close(mail)
			t.Fatal("the code waits for its email")
		}
	}
	start := time.Now()
	_, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Email, Code: "00000000"})
	wantCode(t, err, connect.CodeInvalidArgument)
	if took := time.Since(start); took > 5*wrongCodeTime {
		t.Errorf("a wrong code took %s", took)
	}
	close(mail)
	if err := <-sent; err == nil || codes() != 0 {
		t.Errorf("err = %v, codes left: %d", err, codes())
	}
}

func TestSlackIsntCalledForeverForOneAddress(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_code"}`))
	}))
	defer srv.Close()
	s := testSlack()
	s.baseURL = srv.URL
	var last string
	for range 250 {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/callback?code=junk&state=abc", nil)
		r.Header.Set("Cookie", "__Host-"+stateCookie+"=abc")
		w := httptest.NewRecorder()
		s.Callback(w, r)
		last = w.Header().Get("Location")
	}
	if calls.Load() != 200 || last != "/login?error=slack_busy" {
		t.Errorf("%d calls, then sent to %s", calls.Load(), last)
	}
}

func TestOneAddressCantUseUpTheEmails(t *testing.T) {
	s, _ := testService(t)
	mail := &mailbox{got: map[string][]email.Message{}}
	s.opts = func() Options { return Options{Mailer: mail} }
	s.mailLimit = newFailureLimiter(3, 24*time.Hour)
	ask := func(ip string) error {
		return s.sendAlone(t.Context(), testUser(t, s, true), purposeSignIn, origin{ip: ip})
	}
	for range 3 {
		if err := ask("203.0.113.9"); err != nil {
			t.Fatal(err)
		}
	}
	wantCode(t, ask("203.0.113.9"), connect.CodeResourceExhausted)
	if err := ask("203.0.113.10"); err != nil {
		t.Errorf("another address: %v", err)
	}
}

// Anyone can guess an email that an admin approved.
func TestApprovedEmailCantBeSwapped(t *testing.T) {
	s, mail := testService(t)
	s.opts = func() Options {
		return Options{RequireVerifiedEmail: true, Mailer: mail, AllowSignup: true, SignupEmailDomain: "wisc.edu"}
	}
	approved := "a-" + uuid.NewString()[:8] + "@example.com"
	if _, err := s.q.AddApprovedEmail(t.Context(), db.AddApprovedEmailParams{Email: approved}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM approved_emails WHERE email = $1`, approved)
	})
	res, err := s.Register(t.Context(), registration(approved, ""))
	if err != nil {
		t.Fatal(err)
	}
	cleanupUser(t, s, res)
	code := mail.code(t, approved)
	id := uuid.MustParse(res.GetUser().GetId())
	change := func() error {
		_, err := s.UpdateProfile(sessionCtx(t, s, id), &authv1.UpdateProfileRequest{
			Name: res.GetUser().GetName(), Username: res.GetUser().GetUsername(), Email: "b-" + strings.Replace(approved, "example.com", "wisc.edu", 1),
		})
		return err
	}
	wantCode(t, change(), connect.CodeFailedPrecondition)
	mail.empty(t)
	if _, err := s.VerifyEmail(sessionCtx(t, s, id), &authv1.VerifyEmailRequest{Code: code}); err != nil {
		t.Fatal(err)
	}
	if err := change(); err != nil {
		t.Errorf("after verifying: %v", err)
	}
}

func TestSigningUpAtOnceDoesntListAccounts(t *testing.T) {
	s, _ := testService(t)
	s.opts = func() Options { return Options{AllowSignup: true} }
	u := testUser(t, s, true)
	var taken atomic.Int32
	var wg sync.WaitGroup
	for range 80 {
		wg.Go(func() {
			if _, err := s.Register(t.Context(), registration(u.Email, "")); connect.CodeOf(err) == connect.CodeAlreadyExists {
				taken.Add(1)
			}
		})
	}
	wg.Wait()
	if n := taken.Load(); n != 50 {
		t.Errorf("%d sign-ups found out that the email is taken, want 50", n)
	}
}

func TestInboxFullOfCodesCanStillSignUp(t *testing.T) {
	s, _ := testService(t)
	mail := &mailbox{got: map[string][]email.Message{}}
	s.opts = func() Options { return Options{Mailer: mail, RequireVerifiedEmail: true, AllowSignup: true} }
	req := registration("", "")
	for range 10 {
		s.inboxLimit.fail(purposeVerify + " " + req.GetEmail())
	}
	res, err := s.Register(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	cleanupUser(t, s, res)
	if n := mail.count(req.GetEmail()); n != 0 {
		t.Errorf("%d emails", n)
	}
	u, err := s.q.GetUserByLogin(t.Context(), req.GetUsername())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.sendAlone(t.Context(), u, purposeSignIn, origin{}); err != nil {
		t.Fatal(err)
	}
	in, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Username, Code: mail.last(u.Email)})
	if err != nil || !in.GetUser().GetEmailVerified() {
		t.Errorf("verified = %v, err = %v", in.GetUser().GetEmailVerified(), err)
	}
}

func TestMemberCantFillTheDatabase(t *testing.T) {
	s, _ := testService(t)
	u := testUser(t, s, true)
	first := sessionCtx(t, s, u.ID)
	for range maxSessions {
		if _, err := (Cookies{}).StartSession(t.Context(), s.q, u.ID, MethodPassword); err != nil {
			t.Fatal(err)
		}
	}
	var sessions int
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions WHERE user_id = $1`, u.ID).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != maxSessions {
		t.Errorf("%d sessions, want %d", sessions, maxSessions)
	}
	_, err := lockCaller(first, s.q)
	wantCode(t, err, connect.CodeUnauthenticated)

	setPassword(t, s, u, goodPassword)
	s.profileLimit = newFailureLimiter(2, time.Hour)
	for i, want := range []connect.Code{0, 0, connect.CodeResourceExhausted} {
		_, err := s.ChangePassword(sessionCtx(t, s, u.ID), &authv1.ChangePasswordRequest{CurrentPassword: goodPassword, NewPassword: goodPassword})
		if want == 0 && err != nil || want != 0 && connect.CodeOf(err) != want {
			t.Errorf("change %d: %v", i, err)
		}
	}
}
