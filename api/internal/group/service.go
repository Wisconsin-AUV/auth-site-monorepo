// Package group manages groups of people. What a group gives its members is in
// package access.
package group

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

const (
	maxName        = 60
	maxDescription = 200
	maxAtOnce      = 500
)

type Service struct {
	authv1connect.UnimplementedGroupServiceHandler
	pool *pgxpool.Pool
	q    *db.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

func toProto(g db.Group) *authv1.Group {
	return &authv1.Group{Id: g.ID.String(), Name: g.Name}
}

func clean(name, description string) (string, string, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if name == "" || utf8.RuneCountInString(name) > maxName {
		return "", "", rpc.Invalid("name must be 1 to %d characters", maxName)
	}
	if utf8.RuneCountInString(description) > maxDescription {
		return "", "", rpc.Invalid("description must be at most %d characters", maxDescription)
	}
	return name, description, nil
}

func saveError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "groups_name_key" {
		return connect.NewError(connect.CodeAlreadyExists, errors.New("there's already a group with that name"))
	}
	return rpc.Internal(err, "save group")
}

func record(ctx context.Context, q *db.Queries, action string, g db.Group, details any) error {
	err := audit.Record(ctx, q, audit.Entry{
		Action:     action,
		TargetType: audit.TargetGroup,
		TargetID:   g.ID.String(),
		TargetName: g.Name,
		Details:    details,
	})
	if err != nil {
		return rpc.Internal(err, "record audit entry")
	}
	return nil
}

// apps is what groups give, by group. An unset id is every group.
func (s *Service) apps(ctx context.Context, id pgtype.UUID) (map[uuid.UUID][]*authv1.GroupApp, error) {
	rows, err := s.q.ListGroupAccess(ctx, db.ListGroupAccessParams{GroupID: id})
	if err != nil {
		return nil, rpc.Internal(err, "list access")
	}
	roles, err := access.Roles(ctx, s.q)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]*authv1.GroupApp{}
	for _, r := range rows {
		a := &authv1.GroupApp{App: auth.AppSummary(r.App)}
		for _, role := range roles[r.App.ID] {
			if role.Key == r.AppGroupAccess.Role.String {
				a.Role = access.RoleProto(role)
			}
		}
		out[r.AppGroupAccess.GroupID] = append(out[r.AppGroupAccess.GroupID], a)
	}
	return out, nil
}

// members is who is in groups, by group. An unset id is every group.
func (s *Service) members(ctx context.Context, id pgtype.UUID) (map[uuid.UUID][]*authv1.GroupMember, error) {
	rows, err := s.q.ListGroupMembers(ctx, id)
	if err != nil {
		return nil, rpc.Internal(err, "list members")
	}
	out := map[uuid.UUID][]*authv1.GroupMember{}
	for _, m := range rows {
		out[m.GroupID] = append(out[m.GroupID], &authv1.GroupMember{
			User:     auth.PublicProfile(m.ID, m.Name, m.Username, m.CreatedAt),
			Email:    m.Email,
			Disabled: m.Disabled,
			AddedAt:  timestamppb.New(m.AddedAt.Time),
		})
	}
	return out, nil
}

func (s *Service) ListGroups(ctx context.Context, _ *authv1.ListGroupsRequest) (*authv1.ListGroupsResponse, error) {
	rows, err := s.q.ListGroups(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "list groups")
	}
	apps, err := s.apps(ctx, pgtype.UUID{})
	if err != nil {
		return nil, err
	}
	members, err := s.members(ctx, pgtype.UUID{})
	if err != nil {
		return nil, err
	}
	out := make([]*authv1.GroupSummary, len(rows))
	for i, r := range rows {
		out[i] = &authv1.GroupSummary{
			Group: toProto(r.Group), Description: r.Group.Description, MemberCount: r.MemberCount,
			Apps: apps[r.Group.ID], Members: members[r.Group.ID],
		}
	}
	return &authv1.ListGroupsResponse{Groups: out}, nil
}

func (s *Service) GetGroup(ctx context.Context, req *authv1.GetGroupRequest) (*authv1.GetGroupResponse, error) {
	id, err := rpc.ParseID(req.GetId(), "group")
	if err != nil {
		return nil, err
	}
	g, err := s.q.GetGroup(ctx, id)
	if err != nil {
		return nil, rpc.DBError(err, "group")
	}
	only := pgtype.UUID{Bytes: id, Valid: true}
	members, err := s.members(ctx, only)
	if err != nil {
		return nil, err
	}
	apps, err := s.apps(ctx, only)
	if err != nil {
		return nil, err
	}
	return &authv1.GetGroupResponse{
		Group: &authv1.GroupSummary{
			Group: toProto(g), Description: g.Description, Apps: apps[id],
			MemberCount: int32(len(members[id])), //nolint:gosec // people in a team
		},
		Members: members[id],
	}, nil
}

func (s *Service) CreateGroup(ctx context.Context, req *authv1.CreateGroupRequest) (*authv1.CreateGroupResponse, error) {
	name, description, err := clean(req.GetName(), req.GetDescription())
	if err != nil {
		return nil, err
	}
	var g db.Group
	err = rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		if g, err = q.CreateGroup(ctx, db.CreateGroupParams{Name: name, Description: description}); err != nil {
			return saveError(err)
		}
		return record(ctx, q, audit.GroupCreate, g, nil)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.CreateGroupResponse{Group: toProto(g)}, nil
}

func (s *Service) UpdateGroup(ctx context.Context, req *authv1.UpdateGroupRequest) (*authv1.UpdateGroupResponse, error) {
	name, description, err := clean(req.GetName(), req.GetDescription())
	if err != nil {
		return nil, err
	}
	var g db.Group
	err = s.inTx(ctx, req.GetId(), func(q *db.Queries, before db.Group) error {
		g = before
		details := map[string]any{}
		if before.Name != name {
			details = audit.Change(before.Name, name)
		}
		if before.Description != description {
			details["description"] = description
		}
		if len(details) == 0 {
			return nil
		}
		if g, err = q.UpdateGroup(ctx, db.UpdateGroupParams{ID: g.ID, Name: name, Description: description}); err != nil {
			return saveError(err)
		}
		return record(ctx, q, audit.GroupUpdate, g, details)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.UpdateGroupResponse{Group: toProto(g)}, nil
}

func (s *Service) DeleteGroup(ctx context.Context, req *authv1.DeleteGroupRequest) (*authv1.DeleteGroupResponse, error) {
	err := s.inTx(ctx, req.GetId(), func(q *db.Queries, g db.Group) error {
		members, err := q.ListGroupMembers(ctx, pgtype.UUID{Bytes: g.ID, Valid: true})
		if err != nil {
			return rpc.Internal(err, "list members")
		}
		if err := q.DeleteGroup(ctx, g.ID); err != nil {
			return rpc.Internal(err, "delete group")
		}
		return record(ctx, q, audit.GroupDelete, g, map[string]any{"members": len(members)})
	})
	if err != nil {
		return nil, err
	}
	return &authv1.DeleteGroupResponse{}, nil
}

func (s *Service) AddGroupMembers(ctx context.Context, req *authv1.AddGroupMembersRequest) (*authv1.AddGroupMembersResponse, error) {
	if n := len(req.GetUserIds()); n == 0 || n > maxAtOnce {
		return nil, rpc.Invalid("add from 1 to %d people at once", maxAtOnce)
	}
	ids := make([]uuid.UUID, len(req.GetUserIds()))
	for i, raw := range req.GetUserIds() {
		var err error
		if ids[i], err = rpc.ParseID(raw, "user"); err != nil {
			return nil, err
		}
	}
	err := s.inTx(ctx, req.GetGroupId(), func(q *db.Queries, g db.Group) error {
		for _, id := range ids {
			u, err := q.GetUser(ctx, id)
			if err != nil {
				return rpc.DBError(err, "user")
			}
			n, err := q.AddGroupMember(ctx, db.AddGroupMemberParams{GroupID: g.ID, UserID: id})
			if err != nil {
				return rpc.Internal(err, "add member")
			}
			if n == 0 {
				continue
			}
			if err := recordMember(ctx, q, audit.GroupMemberAdd, g, u); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &authv1.AddGroupMembersResponse{}, nil
}

func (s *Service) RemoveGroupMember(ctx context.Context, req *authv1.RemoveGroupMemberRequest) (*authv1.RemoveGroupMemberResponse, error) {
	id, err := rpc.ParseID(req.GetUserId(), "user")
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, req.GetGroupId(), func(q *db.Queries, g db.Group) error {
		u, err := q.GetUser(ctx, id)
		if err != nil {
			return rpc.DBError(err, "user")
		}
		n, err := q.RemoveGroupMember(ctx, db.RemoveGroupMemberParams{GroupID: g.ID, UserID: id})
		if err != nil {
			return rpc.Internal(err, "remove member")
		}
		if n == 0 {
			return nil
		}
		return recordMember(ctx, q, audit.GroupMemberRemove, g, u)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.RemoveGroupMemberResponse{}, nil
}

// recordMember is filed under the person, whose access is what changed.
func recordMember(ctx context.Context, q *db.Queries, action string, g db.Group, u db.User) error {
	err := audit.Record(ctx, q, audit.Entry{
		Action:     action,
		TargetType: audit.TargetUser,
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    map[string]any{"group": g.Name},
	})
	if err != nil {
		return rpc.Internal(err, "record audit entry")
	}
	return nil
}

// inTx runs fn in a transaction with the group it acts on.
func (s *Service) inTx(ctx context.Context, rawID string, fn func(q *db.Queries, g db.Group) error) error {
	id, err := rpc.ParseID(rawID, "group")
	if err != nil {
		return err
	}
	return rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		g, err := q.GetGroup(ctx, id)
		if err != nil {
			return rpc.DBError(err, "group")
		}
		return access.Guard(ctx, q, func() error { return fn(q, g) })
	})
}
