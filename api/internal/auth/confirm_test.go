package auth

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/emptypb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

const goodPassword = "Correct-Horse-9"

// asksToConfirm reports whether err is one the web app answers by asking for
// the password.
func asksToConfirm(err error) bool {
	var cerr *connect.Error
	if !errors.As(err, &cerr) || cerr.Code() != connect.CodeFailedPrecondition {
		return false
	}
	return slices.ContainsFunc(cerr.Details(), func(d *connect.ErrorDetail) bool {
		v, err := d.Value()
		_, ok := v.(*authv1.ConfirmationRequired)
		return err == nil && ok
	})
}

// oldCtx is a call on the account site from someone who signed in an hour ago.
func oldCtx(t *testing.T, s *Service, u db.User) context.Context {
	t.Helper()
	sess, _ := SessionFrom(sessionCtx(t, s, u.ID))
	sess.SignedInAt = time.Now().Add(-time.Hour)
	return withSession(WithSite(t.Context(), AccountSite), sess)
}

func confirmed(ctx context.Context) context.Context {
	s, _ := SessionFrom(ctx)
	s.ConfirmedAt = time.Now()
	return withSession(ctx, s)
}

func TestOldSessionsCantUseSensitiveProcedures(t *testing.T) {
	// These change nothing a copied session could profit from. Every other change
	// an admin can make has to ask who they are.
	harmless := []string{
		authv1connect.AdminServiceSendTestEmailProcedure,
		authv1connect.DatabaseServiceCreateBackupProcedure,
		authv1connect.SettingsCheckServiceCheckSlackCredentialsProcedure,
		authv1connect.SettingsCheckServiceSendEmailPreviewProcedure,
		authv1connect.SettingsCheckServiceStartSlackTestProcedure,
		authv1connect.UserServiceSendPasswordResetProcedure,
	}
	var got []string
	for procedure, need := range policies[AccountSite] {
		_, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
		switch {
		case need == recentAdmin:
			got = append(got, procedure)
		case need == admin && !strings.HasPrefix(method, "List") && !strings.HasPrefix(method, "Get") && !slices.Contains(harmless, procedure):
			t.Errorf("%s doesn't need a recent sign-in", procedure)
		}
	}
	for _, procedure := range []string{
		authv1connect.DatabaseServiceGetBackupDownloadProcedure,
		authv1connect.UserServiceDeactivateUserProcedure,
	} {
		if !slices.Contains(got, procedure) {
			t.Errorf("%s doesn't need a recent sign-in", procedure)
		}
	}

	old, recent := time.Now().Add(-recentFor-time.Second), time.Now().Add(-recentFor+time.Minute)
	sessions := map[string]Session{
		"old":           {Admin: true, SignedInAt: old},
		"old-confirmed": {Admin: true, SignedInAt: old, ConfirmedAt: old},
		"signed-in":     {Admin: true, SignedInAt: recent},
		"confirmed":     {Admin: true, SignedInAt: old, ConfirmedAt: recent},
		"not-an-admin":  {SignedInAt: recent, ConfirmedAt: recent},
	}
	opts := connect.WithInterceptors(rpc.ErrorInterceptor{}, NewInterceptor(lookupFrom(sessions), Cookies{}))
	mux := http.NewServeMux()
	for _, procedure := range got {
		mux.Handle(procedure, connect.NewUnaryHandler(procedure,
			func(context.Context, *connect.Request[emptypb.Empty]) (*connect.Response[emptypb.Empty], error) {
				return connect.NewResponse(&emptypb.Empty{}), nil
			}, opts))
	}
	srv := httptest.NewServer(onSite(AccountSite, mux))
	defer srv.Close()

	for _, procedure := range got {
		for _, token := range slices.Sorted(maps.Keys(sessions)) {
			c := connect.NewClient[emptypb.Empty, emptypb.Empty](srv.Client(), srv.URL+procedure, withCookie(token))
			_, err := c.CallUnary(t.Context(), connect.NewRequest(&emptypb.Empty{}))
			switch token {
			case "old", "old-confirmed":
				if !asksToConfirm(err) {
					t.Errorf("%s with %s: err = %v", procedure, token, err)
				}
			case "not-an-admin":
				if connect.CodeOf(err) != connect.CodePermissionDenied {
					t.Errorf("%s with %s: err = %v", procedure, token, err)
				}
			default:
				if err != nil {
					t.Errorf("%s with %s: %v", procedure, token, err)
				}
			}
		}
	}
}

func TestOldSessionCantChangeEmail(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, true)
	ctx := oldCtx(t, s, u)
	u, err := s.q.GetUser(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := "new-" + u.Email
	change := &authv1.UpdateProfileRequest{Name: "Josh Giddey", Username: u.Username, Email: next}

	_, err = s.UpdateProfile(ctx, change)
	if !asksToConfirm(err) {
		t.Fatalf("err = %v", err)
	}
	_, err = s.UpdateProfile(WithSite(ctx, SignInSite), change)
	if wantCode(t, err, connect.CodeFailedPrecondition); asksToConfirm(err) {
		t.Error("asks for a password on the sign-in site, which can't check it")
	}
	mail.empty(t)
	if now, err := s.q.GetUser(t.Context(), u.ID); err != nil || now != u {
		t.Errorf("user = %+v, %v", now, err)
	}

	// The rest of the profile isn't sensitive.
	if _, err := s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: "Josh Giddey", Username: u.Username, Email: u.Email}); err != nil {
		t.Error(err)
	}
	if _, err := s.UpdateProfile(confirmed(ctx), change); err != nil {
		t.Fatal(err)
	}
	mail.code(t, next)
}

func TestOldSessionCantSetFirstPassword(t *testing.T) {
	s, _ := testService(t)
	u := testUser(t, s, true)
	ctx := oldCtx(t, s, u)
	req := &authv1.ChangePasswordRequest{NewPassword: goodPassword}

	if _, err := s.ChangePassword(ctx, req); !asksToConfirm(err) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.q.GetPasswordHash(t.Context(), u.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("a password was set: %v", err)
	}
	// There is nothing to confirm with.
	_, err := s.ConfirmPassword(ctx, &authv1.ConfirmPasswordRequest{})
	if wantCode(t, err, connect.CodeFailedPrecondition); asksToConfirm(err) {
		t.Error("asks for a password they don't have")
	}
	if _, err := s.ChangePassword(confirmed(ctx), req); err != nil {
		t.Fatal(err)
	}
	// Now the current password is the check.
	_, err = s.ChangePassword(confirmed(ctx), req)
	wantCode(t, err, connect.CodeInvalidArgument)
	if _, err := s.ChangePassword(oldCtx(t, s, u), &authv1.ChangePasswordRequest{
		CurrentPassword: goodPassword, NewPassword: goodPassword + "!",
	}); err != nil {
		t.Error(err)
	}
}

func TestStolenSessionCantGuessThePassword(t *testing.T) {
	confirm := func(s *Service, ctx context.Context, guess string) error {
		_, err := s.ConfirmPassword(ctx, &authv1.ConfirmPasswordRequest{Password: guess})
		return err
	}
	change := func(s *Service, ctx context.Context, guess string) error {
		_, err := s.ChangePassword(ctx, &authv1.ChangePasswordRequest{CurrentPassword: guess, NewPassword: goodPassword + "!"})
		return err
	}
	for name, guess := range map[string]func(*Service, context.Context, string) error{"confirm": confirm, "change": change} {
		t.Run(name, func(t *testing.T) {
			s, _ := testService(t)
			u, other := testUser(t, s, true), testUser(t, s, true)
			setPassword(t, s, u, goodPassword)
			setPassword(t, s, other, goodPassword)

			// All at once, so none has failed yet when the rest start.
			errs := make(chan error, 30)
			var wg sync.WaitGroup
			stolen := oldCtx(t, s, u)
			for range cap(errs) {
				wg.Go(func() { errs <- guess(s, stolen, "Wrong-Horse-9") })
			}
			wg.Wait()
			close(errs)
			var checked int
			for err := range errs {
				if connect.CodeOf(err) == connect.CodeInvalidArgument {
					checked++
				} else {
					wantCode(t, err, connect.CodeResourceExhausted)
				}
			}
			if checked != 5 {
				t.Errorf("%d guesses were checked, want 5", checked)
			}

			// Even the right one is refused now, either way.
			wantCode(t, confirm(s, oldCtx(t, s, u), goodPassword), connect.CodeResourceExhausted)
			wantCode(t, change(s, oldCtx(t, s, u), goodPassword), connect.CodeResourceExhausted)
			if err := change(s, oldCtx(t, s, other), goodPassword); err != nil {
				t.Errorf("someone else is locked out: %v", err)
			}
		})
	}
}

func (b inbox) next(t *testing.T) email.Message {
	t.Helper()
	select {
	case m := <-b:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no email sent")
		return email.Message{}
	}
}

func TestSensitiveChangesAreEmailed(t *testing.T) {
	const passwordSubject, emailSubject = "Your Wisconsin AUV password was changed", "Your Wisconsin AUV email was changed"
	for _, tt := range []struct {
		name             string
		verified, verify bool
		change           func(*testing.T, *Service, inbox, db.User) error
		subject          string
		says             []string
	}{
		{
			"password changed", true, true, func(t *testing.T, s *Service, _ inbox, u db.User) error {
				_, err := s.ChangePassword(sessionCtx(t, s, u.ID), &authv1.ChangePasswordRequest{NewPassword: goodPassword})
				return err
			}, passwordSubject, []string{"Unknown device", "https://auth.example.com/reset-password"},
		},
		{
			"password reset", true, true, func(t *testing.T, s *Service, mail inbox, u db.User) error {
				if _, err := s.RequestPasswordReset(t.Context(), &authv1.RequestPasswordResetRequest{Login: u.Email}); err != nil {
					return err
				}
				_, err := s.ResetPassword(t.Context(), &authv1.ResetPasswordRequest{
					Login: u.Email, Code: mail.code(t, u.Email), NewPassword: goodPassword,
				})
				return err
			}, passwordSubject, []string{"Unknown device"},
		},
		{
			"password set by an admin", true, true, func(t *testing.T, s *Service, _ inbox, u db.User) error {
				s.NotifyPasswordSet(t.Context(), u)
				return nil
			}, passwordSubject, []string{"was changed by an admin at"},
		},
		{
			"email changed", true, false, func(t *testing.T, s *Service, _ inbox, u db.User) error {
				_, err := s.UpdateProfile(sessionCtx(t, s, u.ID), &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: "new-" + u.Email})
				return err
			}, emailSubject, []string{"new-", "Unknown device"},
		},
		{
			"new email verified", true, true, func(t *testing.T, s *Service, mail inbox, u db.User) error {
				_, err := s.UpdateProfile(sessionCtx(t, s, u.ID), &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: "new-" + u.Email})
				if err != nil {
					return err
				}
				code := mail.code(t, "new-"+u.Email)
				mail.empty(t)
				_, err = s.VerifyEmail(sessionCtx(t, s, u.ID), &authv1.VerifyEmailRequest{Code: code})
				return err
			}, emailSubject, []string{"new-", "Unknown device"},
		},
		{
			"typo fixed while signing up", false, true, func(t *testing.T, s *Service, mail inbox, u db.User) error {
				_, err := s.UpdateProfile(sessionCtx(t, s, u.ID), &authv1.UpdateProfileRequest{Name: u.Name, Username: u.Username, Email: "new-" + u.Email})
				if err != nil {
					return err
				}
				_, err = s.VerifyEmail(sessionCtx(t, s, u.ID), &authv1.VerifyEmailRequest{Code: mail.code(t, "new-"+u.Email)})
				return err
			}, "", nil,
		},
		{
			"only the name changed", true, false, func(t *testing.T, s *Service, _ inbox, u db.User) error {
				_, err := s.UpdateProfile(sessionCtx(t, s, u.ID), &authv1.UpdateProfileRequest{Name: "Josh Giddey", Username: u.Username, Email: u.Email})
				return err
			}, "", nil,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, mail := testService(t)
			s.opts = func() Options {
				return Options{RequireVerifiedEmail: tt.verify, Mailer: mail, SignInURL: "https://auth.example.com"}
			}
			u := testUser(t, s, tt.verified)
			if err := tt.change(t, s, mail, u); err != nil {
				t.Fatal(err)
			}
			if tt.subject == "" {
				mail.empty(t)
				return
			}
			m := mail.next(t)
			if m.To != u.Email || m.Subject != tt.subject {
				t.Errorf("sent %q to %s, want %q to %s", m.Subject, m.To, tt.subject, u.Email)
			}
			for _, want := range append(tt.says, "@"+u.Username) {
				if !strings.Contains(m.Text, want) {
					t.Errorf("email doesn't say %q:\n%s", want, m.Text)
				}
			}
			mail.empty(t)
		})
	}
}

type brokenMailer struct{}

func (brokenMailer) Send(context.Context, email.Message) error { return errors.New("mail is down") }

func TestChangesDontNeedTheEmail(t *testing.T) {
	for name, mailer := range map[string]email.Sender{"broken": brokenMailer{}, "none": nil} {
		s, _ := testService(t)
		s.opts = func() Options { return Options{Mailer: mailer} }
		u := testUser(t, s, true)
		if _, err := s.ChangePassword(sessionCtx(t, s, u.ID), &authv1.ChangePasswordRequest{NewPassword: goodPassword}); err != nil {
			t.Errorf("%s mailer: %v", name, err)
		}
	}
}
