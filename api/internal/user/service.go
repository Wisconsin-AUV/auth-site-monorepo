package user

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/attribute"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

var errSelf = connect.NewError(connect.CodeFailedPrecondition,
	errors.New("you can't sign out, deactivate, or delete yourself here; ask another admin"))

// PasswordResetter emails users about their passwords.
type PasswordResetter interface {
	// SendPasswordReset sends a reset code with the caller's transaction.
	SendPasswordReset(ctx context.Context, q *db.Queries, u db.User) error
	// NotifyPasswordSet says an admin set their password, once that is saved.
	NotifyPasswordSet(ctx context.Context, u db.User)
}

type Service struct {
	authv1connect.UnimplementedUserServiceHandler
	pool   *pgxpool.Pool
	q      *db.Queries
	resets PasswordResetter
}

func NewService(pool *pgxpool.Pool, resets PasswordResetter) *Service {
	return &Service{pool: pool, q: db.New(pool), resets: resets}
}

// target parses the user ID and rejects the caller acting on themselves,
// which keeps at least one admin around.
func target(ctx context.Context, id string) (uuid.UUID, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, rpc.Invalid("invalid user id")
	}
	if sess, ok := auth.SessionFrom(ctx); ok && sess.User.ID == uid {
		return uuid.Nil, errSelf
	}
	return uid, nil
}

func record(ctx context.Context, q *db.Queries, action string, u db.User, details any) error {
	err := audit.Record(ctx, q, audit.Entry{
		Action:     action,
		TargetType: audit.TargetUser,
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    details,
	})
	if err != nil {
		return rpc.Internal(err, "record audit entry")
	}
	return nil
}

func (s *Service) ListUsers(ctx context.Context, _ *authv1.ListUsersRequest) (*authv1.ListUsersResponse, error) {
	rows, err := s.q.ListUsers(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "list users")
	}
	values, err := s.q.ListUserAttributes(ctx, pgtype.UUID{})
	if err != nil {
		return nil, rpc.Internal(err, "list attributes")
	}
	attributes := map[uuid.UUID][]*authv1.AttributeValue{}
	for _, v := range values {
		attributes[v.UserID] = append(attributes[v.UserID], attribute.ValueProto(v.AttributeID, v.Value))
	}
	out := make([]*authv1.User, len(rows))
	for i, r := range rows {
		out[i] = auth.ListedToProto(r)
		out[i].Attributes = attributes[r.User.ID]
	}
	return &authv1.ListUsersResponse{Users: out}, nil
}

func (s *Service) SetUserPassword(ctx context.Context, req *authv1.SetUserPasswordRequest) (*authv1.SetUserPasswordResponse, error) {
	id, err := uuid.Parse(req.GetId())
	if err != nil {
		return nil, rpc.Invalid("invalid user id")
	}
	if err := auth.ValidatePassword(req.GetPassword()); err != nil {
		return nil, rpc.Invalid("%s", err)
	}
	hash, err := auth.HashPassword(req.GetPassword())
	if err != nil {
		return nil, rpc.Internal(err, "hash password")
	}

	var owner db.User
	err = s.inTx(ctx, id, func(q *db.Queries, u db.User) error {
		owner = u
		if err := q.SetPassword(ctx, db.SetPasswordParams{UserID: id, Hash: hash}); err != nil {
			return rpc.Internal(err, "set password")
		}
		if err := q.DeleteUserSessions(ctx, id); err != nil {
			return rpc.Internal(err, "delete sessions")
		}
		if err := q.DeleteUserEmailCodes(ctx, id); err != nil {
			return rpc.Internal(err, "delete codes")
		}
		return record(ctx, q, audit.UserPassword, u, nil)
	})
	if err != nil {
		return nil, err
	}
	s.resets.NotifyPasswordSet(ctx, owner)
	return &authv1.SetUserPasswordResponse{}, nil
}

func (s *Service) DeleteUser(ctx context.Context, req *authv1.DeleteUserRequest) (*authv1.DeleteUserResponse, error) {
	id, err := target(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, id, func(q *db.Queries, u db.User) error {
		// Two admins could be deleting each other.
		return access.Guard(ctx, q, func() error {
			// Their invites have to be found before they lose their creator.
			if _, err := q.SetUserDisabled(ctx, db.SetUserDisabledParams{ID: id, Disabled: true}); err != nil {
				return rpc.Internal(err, "deactivate")
			}
			if err := access.EndLost(ctx, q); err != nil {
				return err
			}
			if _, err := q.DeleteUser(ctx, id); err != nil {
				return rpc.Internal(err, "delete user")
			}
			return record(ctx, q, audit.UserDelete, u, nil)
		})
	})
	if err != nil {
		return nil, err
	}
	return &authv1.DeleteUserResponse{}, nil
}

func (s *Service) SignOutUser(ctx context.Context, req *authv1.SignOutUserRequest) (*authv1.SignOutUserResponse, error) {
	id, err := target(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, id, func(q *db.Queries, u db.User) error {
		if err := q.DeleteUserSessions(ctx, id); err != nil {
			return rpc.Internal(err, "delete sessions")
		}
		if err := q.DeleteUserEmailCodes(ctx, id); err != nil {
			return rpc.Internal(err, "delete codes")
		}
		return record(ctx, q, audit.UserSignOut, u, nil)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SignOutUserResponse{}, nil
}

func (s *Service) MarkEmailVerified(ctx context.Context, req *authv1.MarkEmailVerifiedRequest) (*authv1.MarkEmailVerifiedResponse, error) {
	id, err := uuid.Parse(req.GetId())
	if err != nil {
		return nil, rpc.Invalid("invalid user id")
	}
	var out *authv1.User
	err = s.inTx(ctx, id, func(q *db.Queries, u db.User) error {
		if u.Email != req.GetEmail() {
			return connect.NewError(connect.CodeFailedPrecondition, errors.New("their email just changed; check it again"))
		}
		v, err := q.MarkEmailVerified(ctx, db.MarkEmailVerifiedParams{ID: id, Email: u.Email})
		if err != nil {
			return rpc.Internal(err, "mark email verified")
		}
		if out, err = auth.ToProto(ctx, q, v); err != nil {
			return err
		}
		if u.EmailVerifiedAt.Valid {
			return nil
		}
		return record(ctx, q, audit.UserVerifyEmail, u, map[string]any{"email": u.Email})
	})
	if err != nil {
		return nil, err
	}
	return &authv1.MarkEmailVerifiedResponse{User: out}, nil
}

// deactivate signs u out everywhere, returning how many sessions that ended,
// and drops the codes they could still sign in with.
func deactivate(ctx context.Context, q *db.Queries, u db.User) (db.User, int64, error) {
	u, err := q.SetUserDisabled(ctx, db.SetUserDisabledParams{ID: u.ID, Disabled: true})
	if err != nil {
		return u, 0, rpc.Internal(err, "deactivate")
	}
	ended, err := q.EndUserSessions(ctx, u.ID)
	if err != nil {
		return u, 0, rpc.Internal(err, "delete sessions")
	}
	if err := q.DeleteUserEmailCodes(ctx, u.ID); err != nil {
		return u, 0, rpc.Internal(err, "delete codes")
	}
	return u, ended, record(ctx, q, audit.UserDisable, u, map[string]any{"sessions_ended": ended})
}

func reactivate(ctx context.Context, q *db.Queries, u db.User) (db.User, error) {
	u, err := q.SetUserDisabled(ctx, db.SetUserDisabledParams{ID: u.ID, Disabled: false})
	if err != nil {
		return u, rpc.Internal(err, "reactivate")
	}
	return u, record(ctx, q, audit.UserEnable, u, nil)
}

func (s *Service) DeactivateUser(ctx context.Context, req *authv1.DeactivateUserRequest) (*authv1.DeactivateUserResponse, error) {
	id, err := target(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	out := &authv1.DeactivateUserResponse{}
	err = s.inTx(ctx, id, func(q *db.Queries, u db.User) error {
		var err error
		if !u.Disabled {
			// Two admins could be deactivating each other.
			err = access.Guard(ctx, q, func() (err error) {
				u, out.SessionsEnded, err = deactivate(ctx, q, u)
				return err
			})
			if err != nil {
				return err
			}
		}
		out.User, err = auth.ToProto(ctx, q, u)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) ReactivateUser(ctx context.Context, req *authv1.ReactivateUserRequest) (*authv1.ReactivateUserResponse, error) {
	id, err := target(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	var out *authv1.User
	err = s.inTx(ctx, id, func(q *db.Queries, u db.User) error {
		var err error
		if u.Disabled {
			// They may have been an admin before.
			err = access.Guard(ctx, q, func() (err error) {
				u, err = reactivate(ctx, q, u)
				return err
			})
			if err != nil {
				return err
			}
		}
		out, err = auth.ToProto(ctx, q, u)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &authv1.ReactivateUserResponse{User: out}, nil
}

func (s *Service) SendPasswordReset(ctx context.Context, req *authv1.SendPasswordResetRequest) (*authv1.SendPasswordResetResponse, error) {
	id, err := uuid.Parse(req.GetId())
	if err != nil {
		return nil, rpc.Invalid("invalid user id")
	}
	err = s.inTx(ctx, id, func(q *db.Queries, u db.User) error {
		if u.Disabled {
			return connect.NewError(connect.CodeFailedPrecondition, errors.New("reactivate this account first"))
		}
		// Recorded before sending, so an email never goes out without an entry.
		if err := record(ctx, q, audit.UserPasswordReset, u, map[string]any{"email": u.Email}); err != nil {
			return err
		}
		return s.resets.SendPasswordReset(ctx, q, u)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SendPasswordResetResponse{}, nil
}

func (s *Service) ListUserPasskeys(ctx context.Context, req *authv1.ListUserPasskeysRequest) (*authv1.ListUserPasskeysResponse, error) {
	id, err := uuid.Parse(req.GetUserId())
	if err != nil {
		return nil, rpc.Invalid("invalid user id")
	}
	out, err := auth.ListPasskeys(ctx, s.q, id)
	if err != nil {
		return nil, err
	}
	return &authv1.ListUserPasskeysResponse{Passkeys: out}, nil
}

func (s *Service) RemoveUserPasskey(ctx context.Context, req *authv1.RemoveUserPasskeyRequest) (*authv1.RemoveUserPasskeyResponse, error) {
	owner, err := uuid.Parse(req.GetUserId())
	if err != nil {
		return nil, rpc.Invalid("invalid user id")
	}
	id, err := uuid.Parse(req.GetPasskeyId())
	if err != nil {
		return nil, rpc.Invalid("invalid passkey id")
	}
	err = s.inTx(ctx, owner, func(q *db.Queries, u db.User) error {
		p, err := q.DeletePasskey(ctx, db.DeletePasskeyParams{ID: id, UserID: owner})
		if err != nil {
			return rpc.DBError(err, "passkey")
		}
		return record(ctx, q, audit.UserPasskeyRemove, u, auth.PasskeyDetails(p))
	})
	if err != nil {
		return nil, err
	}
	return &authv1.RemoveUserPasskeyResponse{}, nil
}

// inTx runs fn in a transaction with the user it acts on, locked.
func (s *Service) inTx(ctx context.Context, id uuid.UUID, fn func(q *db.Queries, u db.User) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	u, err := q.LockUser(ctx, id)
	if err != nil {
		return rpc.DBError(err, "user")
	}
	if err := fn(q, u); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return rpc.Internal(err, "commit")
	}
	return nil
}
