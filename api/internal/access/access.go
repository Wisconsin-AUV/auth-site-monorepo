// Package access decides who can use which app, and as what. The rules
// themselves are the app_access view in the database.
package access

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

var errOwnAdmin = connect.NewError(connect.CodeFailedPrecondition,
	errors.New("you can't remove your own admin role, or make changes after losing it; ask another admin"))

// EndLost takes back what a change to who can use what left behind: sign-ins
// to apps someone can't use anymore, or has fewer roles in than the app was
// told, and invites from people who are no longer admins.
func EndLost(ctx context.Context, q *db.Queries) error {
	if err := q.EndLostAppSessions(ctx); err != nil {
		return rpc.Internal(err, "sign people out")
	}
	if err := q.SaveAppSessionRoles(ctx); err != nil {
		return rpc.Internal(err, "save roles")
	}
	revoked, err := q.RevokeLostInvites(ctx)
	if err != nil {
		return rpc.Internal(err, "revoke invites")
	}
	for _, inv := range revoked {
		if err := audit.Record(ctx, q, audit.Entry{
			Action:     audit.InviteRevoke,
			TargetType: audit.TargetInvite,
			TargetID:   strconv.FormatInt(inv.ID, 10),
			TargetName: cmp.Or(inv.Email, inv.Note, "Invite link"),
			Details:    map[string]any{"no longer an admin": inv.CreatorName},
		}); err != nil {
			return rpc.Internal(err, "record audit entry")
		}
	}
	return nil
}

// Guard runs fn, a change that could affect who can use what, in q's
// transaction, and then EndLost. Its error must roll that back. It refuses to
// take away the
// caller's own admin role, so there is always at least one admin, and to make
// anyone new an admin unless the caller proved who they are recently.
func Guard(ctx context.Context, q *db.Queries, fn func() error) error {
	change := func() error {
		if err := fn(); err != nil {
			return err
		}
		return EndLost(ctx, q)
	}
	sess, ok := auth.SessionFrom(ctx)
	if !ok {
		return change()
	}
	// Holding this until commit stops two admins from removing each other at
	// once, and two changes from making an admin that neither would alone.
	if _, err := q.LockInternalApp(ctx); err != nil {
		return rpc.Internal(err, "lock app")
	}
	before, err := q.ListAdminGrants(ctx)
	if err != nil {
		return rpc.Internal(err, "list admins")
	}
	if err := change(); err != nil {
		return err
	}
	// Someone may be signing up with an invite that has expired since. They
	// aren't in the list until they're done.
	if err := q.WaitForAdminInvites(ctx); err != nil {
		return rpc.Internal(err, "wait for sign-ups")
	}
	after, err := q.ListAdminGrants(ctx)
	if err != nil {
		return rpc.Internal(err, "list admins")
	}
	if !slices.Contains(after, sess.User.ID.String()) {
		return errOwnAdmin
	}
	if slices.ContainsFunc(after, func(id string) bool { return !slices.Contains(before, id) }) {
		return auth.RequireRecent(ctx)
	}
	return nil
}

// CheckRole refuses a role the app doesn't have, or one it removed unless it
// is in held, the roles whoever is being changed has already.
func CheckRole(roles []db.AppRole, key string, held ...string) error {
	i := slices.IndexFunc(roles, func(r db.AppRole) bool { return r.Key == key })
	if i < 0 {
		return rpc.Invalid("the app has no role %q", key)
	}
	if roles[i].RemovedAt.Valid && !slices.Contains(held, key) {
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("the app no longer has the role %s, so nobody new can be given it", roles[i].Label))
	}
	return nil
}

// Own is a person's own setting for an app, which overrides their groups.
type Own struct {
	Allowed bool
	Roles   []string
}

func (o *Own) describe() string {
	switch {
	case o == nil:
		return "no setting"
	case !o.Allowed:
		return "no access"
	case len(o.Roles) == 0:
		return "access with no role"
	}
	return strings.Join(o.Roles, ", ")
}

func getOwn(ctx context.Context, q *db.Queries, appID, userID uuid.UUID) (*Own, error) {
	row, err := q.GetOwnAccess(ctx, db.GetOwnAccessParams{AppID: appID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // most people have no setting of their own
	}
	if err != nil {
		return nil, fmt.Errorf("load own access: %w", err)
	}
	return &Own{Allowed: row.Allowed, Roles: row.Roles}, nil
}

// SetOwn replaces u's own setting for an app, or removes it if own is nil. The
// app must be locked. It reports whether anything changed.
func SetOwn(ctx context.Context, q *db.Queries, app db.App, u db.User, own *Own) (bool, error) {
	before, err := getOwn(ctx, q, app.ID, u.ID)
	if err != nil {
		return false, err
	}
	if own != nil {
		var held []string
		if before != nil {
			held = before.Roles
		}
		roles, err := q.ListAppRoles(ctx, pgtype.UUID{Bytes: app.ID, Valid: true})
		if err != nil {
			return false, fmt.Errorf("list roles: %w", err)
		}
		for _, key := range own.Roles {
			if err := CheckRole(roles, key, held...); err != nil {
				return false, err
			}
		}
		own = &Own{Allowed: own.Allowed, Roles: slices.Compact(slices.Sorted(slices.Values(own.Roles)))}
	}
	if (own == nil) == (before == nil) &&
		(own == nil || own.Allowed == before.Allowed && slices.Equal(own.Roles, before.Roles)) {
		return false, nil
	}

	if err := q.DeleteUserAccess(ctx, db.DeleteUserAccessParams{AppID: app.ID, UserID: u.ID}); err != nil {
		return false, fmt.Errorf("delete own access: %w", err)
	}
	if own != nil {
		if err := q.SaveUserAccess(ctx, db.SaveUserAccessParams{AppID: app.ID, UserID: u.ID, Allowed: own.Allowed}); err != nil {
			return false, fmt.Errorf("save own access: %w", err)
		}
		for _, key := range own.Roles {
			if err := q.AddUserRole(ctx, db.AddUserRoleParams{AppID: app.ID, UserID: u.ID, Role: key}); err != nil {
				return false, fmt.Errorf("save role: %w", err)
			}
		}
	}
	return true, audit.Record(ctx, q, audit.Entry{
		Action:     audit.UserAccess,
		TargetType: audit.TargetUser,
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    map[string]any{"app": app.Name, "from": before.describe(), "to": own.describe()},
	})
}

// The roles of this site's own app.
const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// SetSiteRole gives u exactly one role on this site, whatever their groups say.
// It reports whether anything changed.
func SetSiteRole(ctx context.Context, q *db.Queries, u db.User, role string) (bool, error) {
	site, err := q.LockInternalApp(ctx)
	if err != nil {
		return false, fmt.Errorf("lock app: %w", err)
	}
	now, err := q.GetAccess(ctx, db.GetAccessParams{AppID: site.ID, UserID: u.ID})
	if err != nil {
		return false, fmt.Errorf("load access: %w", err)
	}
	if now.Allowed && slices.Equal(now.Roles, []string{role}) {
		return false, nil
	}
	changed, err := SetOwn(ctx, q, site, u, &Own{Allowed: true, Roles: []string{role}})
	if err != nil {
		return false, err
	}
	return changed, EndLost(ctx, q)
}

func RoleProto(r db.AppRole) *authv1.Role {
	return &authv1.Role{Key: r.Key, Label: r.Label, Permissions: r.Permissions, Removed: r.RemovedAt.Valid}
}

var sources = map[string]authv1.AccessSource{
	"deactivated": authv1.AccessSource_ACCESS_SOURCE_DEACTIVATED,
	"own":         authv1.AccessSource_ACCESS_SOURCE_OWN,
	"groups":      authv1.AccessSource_ACCESS_SOURCE_GROUPS,
	"everyone":    authv1.AccessSource_ACCESS_SOURCE_EVERYONE,
	"none":        authv1.AccessSource_ACCESS_SOURCE_NONE,
}

// Proto describes a in full. roles are the app's.
func Proto(a db.AppAccess, roles []db.AppRole, grants []*authv1.GroupGrant) *authv1.Access {
	out := &authv1.Access{Allowed: a.Allowed, Source: sources[a.Source], Groups: grants}
	for _, key := range a.Roles {
		for _, r := range roles {
			if r.Key == key {
				out.Roles = append(out.Roles, RoleProto(r))
			}
		}
	}
	return out
}

// Roles is every app's roles, by app.
func Roles(ctx context.Context, q *db.Queries) (map[uuid.UUID][]db.AppRole, error) {
	rows, err := q.ListAppRoles(ctx, pgtype.UUID{})
	if err != nil {
		return nil, rpc.Internal(err, "list roles")
	}
	out := map[uuid.UUID][]db.AppRole{}
	for _, r := range rows {
		out[r.AppID] = append(out[r.AppID], r)
	}
	return out, nil
}
