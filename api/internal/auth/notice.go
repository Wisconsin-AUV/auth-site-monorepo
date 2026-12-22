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
func (s *Service) notify(ctx context.Context, to string, n email.Notice, render func(string, email.Notice) (email.Message, error)) {
	opts := s.opts()
	if opts.Mailer == nil {
		return
	}
	now := time.Now().UTC()
	n.Time = now.Format(email.TimeFormat)
	n.Team = opts.TeamName
	n.Year = now.Year()
	n.ResetURL = opts.SignInURL + "/reset-password"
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

func (s *Service) notifyPassword(ctx context.Context, to, username string) {
	s.notify(ctx, to, email.Notice{Username: username, By: s.byCaller(ctx)}, email.PasswordChanged)
}

// notifyEmail goes to the address the account had, whose owner may not be the
// one who changed it.
func (s *Service) notifyEmail(ctx context.Context, before, after db.User) {
	s.notify(ctx, before.Email, email.Notice{
		Username: after.Username, NewEmail: after.Email, By: s.byCaller(ctx),
	}, email.EmailChanged)
}

// NotifyPasswordSet tells u that an admin set their password.
func (s *Service) NotifyPasswordSet(ctx context.Context, u db.User) {
	s.notify(ctx, u.Email, email.Notice{Username: u.Username, By: "by an admin"}, email.PasswordChanged)
}
