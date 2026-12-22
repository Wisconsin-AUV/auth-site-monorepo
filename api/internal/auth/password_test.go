package auth

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

func setPassword(t *testing.T, s *Service, u db.User, password string) {
	t.Helper()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.q.SetPassword(t.Context(), db.SetPasswordParams{UserID: u.ID, Hash: hash}); err != nil {
		t.Fatal(err)
	}
}

func TestLogin(t *testing.T) {
	s, _ := testService(t)
	const password = "Correct-Horse-9"
	u, noPassword := testUser(t, s, true), testUser(t, s, true)
	setPassword(t, s, u, password)

	for _, login := range []string{u.Username, " " + u.Email + " "} {
		res, err := s.Login(t.Context(), &authv1.LoginRequest{Login: login, Password: password})
		if err != nil {
			t.Fatalf("%q: %v", login, err)
		}
		if res.GetUser().GetId() != u.ID.String() || !res.GetUser().GetHasPassword() {
			t.Errorf("%q signed in as %v", login, res.GetUser())
		}
	}

	// The last two would get in if the hash checked in place of a missing one
	// counted as a match.
	_, want := s.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: "wrong"})
	wantCode(t, want, connect.CodeUnauthenticated)
	for name, req := range map[string]*authv1.LoginRequest{
		"unknown account":                 {Login: "nobody-" + u.Username, Password: password},
		"unknown account, dummy password": {Login: "nobody-" + u.Username, Password: "dummy-password"},
		"no password, dummy password":     {Login: noPassword.Username, Password: "dummy-password"},
	} {
		_, err := s.Login(t.Context(), req)
		if err == nil || err.Error() != want.Error() {
			t.Errorf("%s: err = %v, want %v", name, err, want)
		}
	}

	if _, err := s.q.SetUserDisabled(t.Context(), db.SetUserDisabledParams{ID: u.ID, Disabled: true}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: password})
	wantCode(t, err, connect.CodePermissionDenied)
}

func TestChangePasswordNeedsTheCurrentOne(t *testing.T) {
	s, _ := testService(t)
	u := testUser(t, s, true)
	setPassword(t, s, u, "Correct-Horse-9")
	ctx := sessionCtx(t, s, u.ID)

	_, err := s.ChangePassword(ctx, &authv1.ChangePasswordRequest{CurrentPassword: "wrong", NewPassword: "Another-Horse-9"})
	wantCode(t, err, connect.CodeInvalidArgument)
	if _, err := s.ChangePassword(ctx, &authv1.ChangePasswordRequest{CurrentPassword: "Correct-Horse-9", NewPassword: "Another-Horse-9"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: "Another-Horse-9"}); err != nil {
		t.Errorf("new password: %v", err)
	}
	_, err = s.Login(t.Context(), &authv1.LoginRequest{Login: u.Username, Password: "Correct-Horse-9"})
	wantCode(t, err, connect.CodeUnauthenticated)
}

// Someone can sign up with an email that isn't theirs. When its owner arrives
// through Slack, the password and sessions already on the account must go.
func TestSlackTakesOverUnverifiedAccount(t *testing.T) {
	s, _ := testService(t)
	slack := NewSlack(s.pool, func() SlackConfig { return SlackConfig{TeamID: "T1"} }, Cookies{})
	u := testUser(t, s, false)
	setPassword(t, s, u, "Correct-Horse-9")
	if _, err := (Cookies{}).StartSession(t.Context(), s.q, u.ID, MethodPassword); err != nil {
		t.Fatal(err)
	}

	id := slackIdentity{Sub: "U" + u.Username, TeamID: "T1", Name: "Owner", Email: u.Email, EmailVerified: true}
	if _, err := slack.signIn(t.Context(), id, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.q.GetPasswordHash(t.Context(), u.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("password kept: %v", err)
	}
	var sessions int
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions WHERE user_id = $1`, u.ID).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 1 {
		t.Errorf("%d sessions, want only the one from Slack", sessions)
	}
	linked, err := s.q.GetUserByIdentity(t.Context(), db.GetUserByIdentityParams{Provider: providerSlack, Subject: id.Sub})
	if err != nil || linked.ID != u.ID || !linked.EmailVerifiedAt.Valid {
		t.Errorf("linked = %+v, %v", linked, err)
	}

	id.Sub += "x"
	if _, err := slack.signIn(t.Context(), id, ""); !errors.As(err, new(userError)) {
		t.Errorf("a second Slack user with that email: err = %v, want a message for the user", err)
	}
}
