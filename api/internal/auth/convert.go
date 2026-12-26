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

func toProto(u db.User, d db.GetUserDetailsRow) *authv1.User {
	return &authv1.User{
		Id:          u.ID.String(),
		Name:        u.Name,
		Username:    u.Username,
		Email:       u.Email,
		Admin:       d.Admin,
		Disabled:    u.Disabled,
		HasPassword: d.HasPassword,
		SlackLinked: d.SlackLinked,
		HasPasskey:  d.HasPasskey,
		CreatedAt:   timestamp(u.CreatedAt),
		LastLoginAt: timestamp(u.LastLoginAt),

		EmailVerified: u.EmailVerifiedAt.Valid,
		PendingEmail:  u.PendingEmail.String,
	}
}

// ToProto loads the rest of what is known about u and returns the whole
// account.
func ToProto(ctx context.Context, q *db.Queries, u db.User) (*authv1.User, error) {
	d, err := q.GetUserDetails(ctx, u.ID)
	if err != nil {
		return nil, rpc.Internal(err, "load account details")
	}
	return toProto(u, d), nil
}

func ListedToProto(r db.ListUsersRow) *authv1.User {
	u := toProto(r.User, db.GetUserDetailsRow{Admin: r.Admin, HasPassword: r.HasPassword, SlackLinked: r.SlackLinked, HasPasskey: r.HasPasskey})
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

// AppSummary is the part of an app shown wherever it is named.
func AppSummary(a db.App) *authv1.AppSummary {
	return &authv1.AppSummary{Id: a.ID.String(), Name: a.Name, Icon: a.Icon, Url: a.Url, Internal: a.Internal}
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
		msg = "that username is taken. Try another"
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
