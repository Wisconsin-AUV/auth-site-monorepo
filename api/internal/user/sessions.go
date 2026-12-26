package user

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

type SessionService struct {
	authv1connect.UnimplementedSessionServiceHandler
	pool *pgxpool.Pool
	q    *db.Queries
	// own limits how many sessions someone can end, since each is audited.
	own *auth.RequestLimit
}

func NewSessionService(pool *pgxpool.Pool) *SessionService {
	return &SessionService{pool: pool, q: db.New(pool), own: auth.NewRequestLimit(100, time.Hour, nil)}
}

func sessionProto(r db.ListSessionsRow) *authv1.Session {
	return &authv1.Session{
		Id:         r.ID.String(),
		User:       auth.PublicProfile(r.UserID, r.UserName, r.Username, r.UserCreatedAt),
		Ip:         r.Ip,
		Device:     auth.DescribeDevice(r.UserAgent),
		UserAgent:  r.UserAgent,
		CreatedAt:  timestamppb.New(r.CreatedAt.Time),
		LastSeenAt: timestamppb.New(r.LastSeenAt.Time),
		ExpiresAt:  timestamppb.New(r.ExpiresAt.Time),
		Current:    r.Current,
	}
}

func (s *SessionService) list(ctx context.Context, userID pgtype.UUID) ([]*authv1.Session, error) {
	sess, _ := auth.SessionFrom(ctx)
	rows, err := s.q.ListSessions(ctx, db.ListSessionsParams{Current: sess.ID, UserID: userID})
	if err != nil {
		return nil, rpc.Internal(err, "list sessions")
	}
	out := make([]*authv1.Session, len(rows))
	for i, r := range rows {
		out[i] = sessionProto(r)
	}
	return out, nil
}

func (s *SessionService) ListSessions(ctx context.Context, req *authv1.ListSessionsRequest) (*authv1.ListSessionsResponse, error) {
	var userID pgtype.UUID
	if req.GetUserId() != "" {
		id, err := uuid.Parse(req.GetUserId())
		if err != nil {
			return nil, rpc.Invalid("invalid user id")
		}
		userID = pgtype.UUID{Bytes: id, Valid: true}
	}
	out, err := s.list(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &authv1.ListSessionsResponse{Sessions: out}, nil
}

func (s *SessionService) ListMySessions(ctx context.Context, _ *authv1.ListMySessionsRequest) (*authv1.ListMySessionsResponse, error) {
	out, err := s.list(ctx, pgtype.UUID{Bytes: auth.CallerID(ctx), Valid: true})
	if err != nil {
		return nil, err
	}
	return &authv1.ListMySessionsResponse{Sessions: out}, nil
}

func (s *SessionService) RevokeSession(ctx context.Context, req *authv1.RevokeSessionRequest) (*authv1.RevokeSessionResponse, error) {
	if err := s.revoke(ctx, req.GetId(), pgtype.UUID{}); err != nil {
		return nil, err
	}
	return &authv1.RevokeSessionResponse{}, nil
}

func (s *SessionService) RevokeMySession(ctx context.Context, req *authv1.RevokeMySessionRequest) (*authv1.RevokeMySessionResponse, error) {
	if err := s.revoke(ctx, req.GetId(), pgtype.UUID{Bytes: auth.CallerID(ctx), Valid: true}); err != nil {
		return nil, err
	}
	return &authv1.RevokeMySessionResponse{}, nil
}

var errCurrentSession = connect.NewError(connect.CodeFailedPrecondition, errors.New("sign out to end this session"))

// revoke deletes a session, only one of owner's when owner is set. The
// caller's own session is left alone, so nobody cuts off the request that
// shows them the result.
func (s *SessionService) revoke(ctx context.Context, rawID string, owner pgtype.UUID) error {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return rpc.Invalid("invalid session id")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	if sess, _ := auth.SessionFrom(ctx); sess.ID == id {
		return errCurrentSession
	}
	if owner.Valid && !s.own.AllowKey(auth.CallerID(ctx).String()) {
		return connect.NewError(connect.CodeResourceExhausted, errors.New("too many sessions ended; change your password to end them all"))
	}
	row, err := q.DeleteSessionByID(ctx, db.DeleteSessionByIDParams{ID: id, UserID: owner})
	if err != nil {
		return rpc.DBError(err, "session")
	}
	u, err := q.GetUser(ctx, row.UserID)
	if err != nil {
		return rpc.Internal(err, "load user")
	}
	err = audit.Record(ctx, q, audit.Entry{
		Action:     audit.SessionRevoke,
		TargetType: audit.TargetUser,
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    map[string]any{"device": auth.DescribeDevice(row.UserAgent), "ip": row.Ip},
	})
	if err != nil {
		return rpc.Internal(err, "record audit entry")
	}
	if err := tx.Commit(ctx); err != nil {
		return rpc.Internal(err, "commit")
	}
	return nil
}
