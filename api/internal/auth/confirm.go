package auth

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

// recentFor is how long someone can make sensitive changes after proving who
// they are.
const recentFor = 10 * time.Minute

// RequireRecent refuses a caller who hasn't signed in or confirmed their
// password lately, so a session someone else got hold of can't be used to take
// over the account or the site. Calls without a session are the server's own.
func RequireRecent(ctx context.Context) error {
	sess, ok := SessionFrom(ctx)
	if !ok || time.Since(sess.SignedInAt) < recentFor || time.Since(sess.ConfirmedAt) < recentFor {
		return nil
	}
	if siteFrom(ctx) == SignInSite {
		// Passwords can only be confirmed on the account site.
		return connect.NewError(connect.CodeFailedPrecondition,
			errors.New("you signed in a while ago; sign out and back in to change this"))
	}
	err := connect.NewError(connect.CodeFailedPrecondition, errors.New("confirm it's you to continue"))
	d, derr := connect.NewErrorDetail(&authv1.ConfirmationRequired{})
	if derr != nil {
		return rpc.Internal(derr, "describe error")
	}
	err.AddDetail(d)
	return err
}

// checkOwnPassword compares a guess at the caller's password with hash.
func (s *Service) checkOwnPassword(id uuid.UUID, hash, guess string) (bool, error) {
	key := id.String()
	if blocked, wait := s.confirmLimit.attempt(key); blocked {
		return false, tooMany("wrong passwords", wait)
	}
	ok, err := CheckPassword(hash, guess)
	if err != nil {
		return false, rpc.Internal(err, "check password")
	}
	if ok {
		s.confirmLimit.clear(key)
	}
	return ok, nil
}

func (s *Service) ConfirmPassword(ctx context.Context, req *authv1.ConfirmPasswordRequest) (*authv1.ConfirmPasswordResponse, error) {
	sess, _ := SessionFrom(ctx)
	hash, err := s.q.GetPasswordHash(ctx, sess.User.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("your account has no password; sign in again instead"))
	}
	if err != nil {
		return nil, rpc.Internal(err, "load password")
	}
	ok, err := s.checkOwnPassword(sess.User.ID, hash, req.GetPassword())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, rpc.Invalid("incorrect password")
	}
	token := newSessionToken()
	n, err := s.q.ConfirmIDSession(ctx, db.ConfirmIDSessionParams{TokenHash: sess.idHash, NewHash: hashToken(token)})
	if err != nil {
		return nil, rpc.Internal(err, "confirm session")
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to continue"))
	}
	setCookie(ctx, s.opts().Cookies.session(AccountSite, token, time.Now().Add(sessionTTL)))
	return &authv1.ConfirmPasswordResponse{}, nil
}
