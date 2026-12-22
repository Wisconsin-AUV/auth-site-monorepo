package access

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

type Service struct {
	authv1connect.UnimplementedAccessServiceHandler
	pool *pgxpool.Pool
	q    *db.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

func nullable(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func grantProto(g db.ListGrantsRow) *authv1.GroupGrant {
	return &authv1.GroupGrant{Group: &authv1.Group{Id: g.ID.String(), Name: g.Name}, RoleKey: g.Role.String}
}

func (s *Service) ListUserAccess(ctx context.Context, req *authv1.ListUserAccessRequest) (*authv1.ListUserAccessResponse, error) {
	id, err := rpc.ParseID(req.GetUserId(), "user")
	if err != nil {
		return nil, err
	}
	if _, err := s.q.GetUser(ctx, id); err != nil {
		return nil, rpc.DBError(err, "user")
	}
	rows, err := s.q.ListUserAccess(ctx, id)
	if err != nil {
		return nil, rpc.Internal(err, "list access")
	}
	roles, err := Roles(ctx, s.q)
	if err != nil {
		return nil, err
	}
	grants, err := s.q.ListGrants(ctx, db.ListGrantsParams{UserID: nullable(id)})
	if err != nil {
		return nil, rpc.Internal(err, "list grants")
	}
	byApp := map[uuid.UUID][]*authv1.GroupGrant{}
	for _, g := range grants {
		byApp[g.AppID] = append(byApp[g.AppID], grantProto(g))
	}
	groups, err := s.q.ListUserGroups(ctx, id)
	if err != nil {
		return nil, rpc.Internal(err, "list groups")
	}

	out := &authv1.ListUserAccessResponse{}
	for _, r := range rows {
		a := &authv1.AppAccess{
			App:    auth.AppSummary(r.App),
			Access: Proto(r.AppAccess, roles[r.App.ID], byApp[r.App.ID]),
		}
		for _, role := range roles[r.App.ID] {
			a.AvailableRoles = append(a.AvailableRoles, RoleProto(role))
		}
		out.Apps = append(out.Apps, a)
	}
	for _, g := range groups {
		out.Groups = append(out.Groups, &authv1.Group{Id: g.ID.String(), Name: g.Name})
	}
	return out, nil
}

func (s *Service) ListAppAccess(ctx context.Context, req *authv1.ListAppAccessRequest) (*authv1.ListAppAccessResponse, error) {
	id, err := rpc.ParseID(req.GetAppId(), "app")
	if err != nil {
		return nil, err
	}
	if _, err := s.q.GetApp(ctx, id); err != nil {
		return nil, rpc.DBError(err, "app")
	}
	rows, err := s.q.ListAppAccess(ctx, id)
	if err != nil {
		return nil, rpc.Internal(err, "list access")
	}
	roles, err := s.q.ListAppRoles(ctx, nullable(id))
	if err != nil {
		return nil, rpc.Internal(err, "list roles")
	}
	grants, err := s.q.ListGrants(ctx, db.ListGrantsParams{AppID: nullable(id)})
	if err != nil {
		return nil, rpc.Internal(err, "list grants")
	}
	byUser := map[uuid.UUID][]*authv1.GroupGrant{}
	for _, g := range grants {
		byUser[g.UserID] = append(byUser[g.UserID], grantProto(g))
	}

	out := &authv1.ListAppAccessResponse{}
	for _, r := range rows {
		out.Users = append(out.Users, &authv1.UserAccess{
			User:   auth.PublicProfile(r.AppAccess.UserID, r.Name, r.Username, r.CreatedAt),
			Email:  r.Email,
			Access: Proto(r.AppAccess, roles, byUser[r.AppAccess.UserID]),
		})
	}
	return out, nil
}

func (s *Service) SetUserAccess(ctx context.Context, req *authv1.SetUserAccessRequest) (*authv1.SetUserAccessResponse, error) {
	userID, err := rpc.ParseID(req.GetUserId(), "user")
	if err != nil {
		return nil, err
	}
	var own *Own
	if o := req.GetOwn(); o != nil {
		if !o.GetAllowed() && len(o.GetRoleKeys()) > 0 {
			return nil, rpc.Invalid("someone with no access can't have roles")
		}
		own = &Own{Allowed: o.GetAllowed(), Roles: o.GetRoleKeys()}
	}
	err = s.change(ctx, req.GetAppId(), func(q *db.Queries, app db.App) error {
		u, err := q.GetUser(ctx, userID)
		if err != nil {
			return rpc.DBError(err, "user")
		}
		if _, err = SetOwn(ctx, q, app, u, own); err != nil {
			var known *connect.Error
			if errors.As(err, &known) {
				return known
			}
			return rpc.Internal(err, "set access")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SetUserAccessResponse{}, nil
}

func describeGroup(allowed bool, role string) string {
	switch {
	case !allowed:
		return "no access"
	case role == "":
		return "access with no role"
	}
	return role
}

func (s *Service) SetGroupAccess(ctx context.Context, req *authv1.SetGroupAccessRequest) (*authv1.SetGroupAccessResponse, error) {
	groupID, err := rpc.ParseID(req.GetGroupId(), "group")
	if err != nil {
		return nil, err
	}
	allowed, role := req.GetAllowed(), req.GetRoleKey()
	if !allowed && role != "" {
		return nil, rpc.Invalid("a group with no access can't have a role")
	}
	err = s.change(ctx, req.GetAppId(), func(q *db.Queries, app db.App) error {
		g, err := q.GetGroup(ctx, groupID)
		if err != nil {
			return rpc.DBError(err, "group")
		}
		before, err := q.GetGroupAccess(ctx, db.GetGroupAccessParams{AppID: app.ID, GroupID: g.ID})
		had := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return rpc.Internal(err, "load access")
		}
		if had == allowed && before.Role.String == role {
			return nil
		}
		if allowed {
			if role != "" {
				roles, err := q.ListAppRoles(ctx, nullable(app.ID))
				if err != nil {
					return rpc.Internal(err, "list roles")
				}
				if err := CheckRole(roles, role); err != nil {
					return err
				}
			}
			err = q.SaveGroupAccess(ctx, db.SaveGroupAccessParams{
				AppID: app.ID, GroupID: g.ID, Role: pgtype.Text{String: role, Valid: role != ""},
			})
		} else {
			err = q.DeleteGroupAccess(ctx, db.DeleteGroupAccessParams{AppID: app.ID, GroupID: g.ID})
		}
		if err != nil {
			return rpc.Internal(err, "save access")
		}
		err = audit.Record(ctx, q, audit.Entry{
			Action:     audit.GroupAccess,
			TargetType: audit.TargetGroup,
			TargetID:   g.ID.String(),
			TargetName: g.Name,
			Details: map[string]any{
				"app": app.Name, "from": describeGroup(had, before.Role.String), "to": describeGroup(allowed, role),
			},
		})
		if err != nil {
			return rpc.Internal(err, "record audit entry")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SetGroupAccessResponse{}, nil
}

// change runs fn in a transaction with the app locked, and undoes it if the
// caller would stop being an admin.
func (s *Service) change(ctx context.Context, appID string, fn func(q *db.Queries, app db.App) error) error {
	id, err := rpc.ParseID(appID, "app")
	if err != nil {
		return err
	}
	return rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		app, err := q.LockApp(ctx, id)
		if err != nil {
			return rpc.DBError(err, "app")
		}
		if err := fn(q, app); err != nil {
			return err
		}
		if err := q.EndLostAppSessions(ctx); err != nil {
			return rpc.Internal(err, "sign people out")
		}
		return KeepAdmin(ctx, q)
	})
}
