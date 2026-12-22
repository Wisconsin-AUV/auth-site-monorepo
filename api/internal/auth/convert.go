package auth

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

func toProto(u db.User, hasPassword, slackLinked bool) *authv1.User {
	return &authv1.User{
		Id:          u.ID.String(),
		Name:        u.Name,
		Username:    u.Username,
		Email:       u.Email,
		Admin:       u.Admin,
		Disabled:    u.Disabled,
		HasPassword: hasPassword,
		SlackLinked: slackLinked,
		CreatedAt:   timestamp(u.CreatedAt),
		LastLoginAt: timestamp(u.LastLoginAt),

		EmailVerified: u.EmailVerifiedAt.Valid,
		PendingEmail:  u.PendingEmail.String,
	}
}

// ToProto loads how u can sign in and returns the whole account.
func ToProto(ctx context.Context, q *db.Queries, u db.User) (*authv1.User, error) {
	m, err := q.GetSignInMethods(ctx, u.ID)
	if err != nil {
		return nil, rpc.Internal(err, "load sign-in methods")
	}
	return toProto(u, m.HasPassword, m.SlackLinked), nil
}

func ListedToProto(r db.ListUsersRow) *authv1.User {
	u := toProto(r.User, r.HasPassword, r.SlackLinked)
	u.ActiveSessions = r.ActiveSessions
	return u
}

// PublicProfile is the part of a user shown next to what they did.
func PublicProfile(id uuid.UUID, name, username string, createdAt pgtype.Timestamptz) *authv1.Profile {
	return &authv1.Profile{
		Id:        id.String(),
		Name:      name,
		Username:  username,
		CreatedAt: timestamppb.New(createdAt.Time),
	}
}

// DuplicateError turns a unique violation on an account into an AlreadyExists
// error naming the field. It returns nil for any other error.
func DuplicateError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return nil
	}
	msg := "that account already exists"
	switch pgErr.ConstraintName {
	case "users_username_key":
		msg = "that username is taken"
	case "users_email_key":
		msg = "an account with that email already exists"
	case "identities_pkey", "identities_user_id_provider_key":
		msg = "that Slack account is linked to another user"
	}
	return connect.NewError(connect.CodeAlreadyExists, errors.New(msg))
}

func timestamp(t pgtype.Timestamptz) *timestamppb.Timestamp {
	if !t.Valid {
		return nil
	}
	return timestamppb.New(t.Time)
}

func timestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func text(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: true}
}
