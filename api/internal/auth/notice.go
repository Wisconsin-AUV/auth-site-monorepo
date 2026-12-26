package auth

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
)

// notify emails someone about a change to their account that has been saved. It
// sends in the background, since the change stands whether or not this works.
func (s *Service) notify(ctx context.Context, u db.User, n email.Notice, render func(string, email.Notice) (email.Message, error)) {
	opts := s.opts()
	if opts.Mailer == nil {
		return
	}
	to := u.Email
	// The account counts too, or changing its email again and again could send
	// these to a list of people.
	if blocked, _ := attemptAll(limit{s.noticeLimit, u.ID.String()}, limit{s.noticeLimit, to}); blocked {
		return
	}
	n.Username = u.Username
	now := time.Now().UTC()
	n.Time = now.Format(email.TimeFormat)
	n.Team = opts.TeamName
	n.Year = now.Year()
	n.ResetURL = opts.SignInURL + "/reset-password"
	n.AccountURL = opts.AccountURL + "/account"
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	go func() {
		defer cancel()
		msg, err := render(to, n)
		if err == nil {
			err = opts.Mailer.Send(ctx, msg)
		}
		if err != nil {
			slog.Error("send account notice", "err", err)
		}
	}()
}

// byCaller describes who made a change by where it came from.
func (s *Service) byCaller(ctx context.Context) string {
	from := s.origin(ctx)
	return fmt.Sprintf("from %s (%s)", from.ip, from.device)
}

func (s *Service) notifyPassword(ctx context.Context, u db.User) {
	s.notify(ctx, u, email.Notice{By: s.byCaller(ctx)}, email.PasswordChanged)
}

func (s *Service) notifyPasskey(ctx context.Context, u db.User, p db.Passkey) {
	s.notify(ctx, u, email.Notice{By: s.byCaller(ctx), Passkey: passkeyName(p)}, email.PasskeyAdded)
}

// notifyEmail goes to the address the account had, whose owner may not be the
// one who changed it.
func (s *Service) notifyEmail(ctx context.Context, before, after db.User) {
	s.notify(ctx, before, email.Notice{NewEmail: after.Email, By: s.byCaller(ctx)}, email.EmailChanged)
}

// NotifyPasswordSet tells u that an admin set their password.
func (s *Service) NotifyPasswordSet(ctx context.Context, u db.User) {
	s.notify(ctx, u, email.Notice{By: "by an admin"}, email.PasswordChanged)
}
