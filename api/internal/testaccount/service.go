// Package testaccount signs developers in as made-up people with any role in
// the app they're working on, without a password.
package testaccount

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

// emailDomain is under .test, which nobody can ever register, so no code or
// notice for a test account reaches a real inbox.
const emailDomain = "example.test"

var names = []string{
	"Josh Giddey", "Cooper Flagg", "Victor Wembanyama", "Anthony Edwards", "Cade Cunningham",
	"Shai Gilgeous-Alexander", "Luka Dončić", "Jalen Brunson", "Tyrese Haliburton", "Paolo Banchero",
	"Nikola Jokić", "Chet Holmgren", "Alperen Şengün", "Evan Mobley", "Amen Thompson",
	"Giannis Antetokounmpo", "Devin Booker", "Donovan Mitchell", "Jayson Tatum", "Dylan Harper",
}

// Service must only be served on localhost.
type Service struct {
	authv1connect.UnimplementedTestAccountServiceHandler
	pool    *pgxpool.Pool
	cookies auth.Cookies
}

func NewService(pool *pgxpool.Pool, cookies auth.Cookies) *Service {
	return &Service{pool: pool, cookies: cookies}
}

// signingInTo is the app that asked for a sign-in, or this site itself.
func signingInTo(ctx context.Context, q *db.Queries, requestID string) (db.App, error) {
	if requestID == "" {
		a, err := q.LockInternalApp(ctx)
		if err != nil {
			return db.App{}, rpc.Internal(err, "load app")
		}
		return a, nil
	}
	id, err := rpc.ParseID(requestID, "request")
	if err != nil {
		return db.App{}, err
	}
	a, err := q.GetWaitingApp(ctx, id)
	if err != nil {
		return db.App{}, rpc.DBError(err, "sign-in")
	}
	if a, err = q.LockApp(ctx, a.ID); err != nil {
		return db.App{}, rpc.DBError(err, "app")
	}
	return a, nil
}

func (s *Service) ListTestRoles(ctx context.Context, req *authv1.ListTestRolesRequest) (*authv1.ListTestRolesResponse, error) {
	out := &authv1.ListTestRolesResponse{}
	return out, rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		a, err := signingInTo(ctx, q, req.GetRequestId())
		if err != nil {
			return err
		}
		out.App = auth.AppSummary(a)
		roles, err := q.ListAppRoles(ctx, pgtype.UUID{Bytes: a.ID, Valid: true})
		if err != nil {
			return rpc.Internal(err, "list roles")
		}
		for _, r := range roles {
			if !r.RemovedAt.Valid {
				out.Roles = append(out.Roles, access.RoleProto(r))
			}
		}
		return nil
	})
}

func (s *Service) SignInAsTestAccount(ctx context.Context, req *authv1.SignInAsTestAccountRequest) (*authv1.SignInAsTestAccountResponse, error) {
	own := access.Own{Allowed: req.GetAccess().GetAllowed()}
	if own.Allowed {
		own.Roles = slices.Compact(slices.Sorted(slices.Values(req.GetAccess().GetRoleKeys())))
	}
	err := rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		a, err := signingInTo(ctx, q, req.GetRequestId())
		if err != nil {
			return err
		}
		u, err := account(ctx, q, a, own, req.GetNewPerson())
		if err != nil {
			return err
		}
		if u.Disabled {
			return connect.NewError(connect.CodePermissionDenied,
				fmt.Errorf("the test account %s is deactivated. Reactivate it in the admin panel, or sign in as someone new", u.Username))
		}
		// An admin may have changed what the account can do since it was made.
		changed, err := access.SetOwn(ctx, q, a, u, &own)
		if err != nil {
			return serviceError(err, "set access")
		}
		if changed {
			if err := access.EndLost(ctx, q); err != nil {
				return err
			}
		}
		// No method, so apps aren't told that a password was used.
		cookie, err := s.cookies.StartSession(ctx, q, u.ID, "")
		if err != nil {
			return rpc.Internal(err, "start session")
		}
		if info, ok := connect.CallInfoForHandlerContext(ctx); ok {
			info.ResponseHeader().Add("Set-Cookie", cookie.String())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SignInAsTestAccountResponse{}, nil
}

// serviceError keeps an error that is already meant for the caller.
func serviceError(err error, action string) error {
	var known *connect.Error
	if errors.As(err, &known) {
		return err
	}
	return rpc.Internal(err, action)
}

// account finds or makes the account for own in a, which must be locked. Its ID
// is worked out from both. A real account's is random, so this can never sign
// someone in as one, whatever its username or email.
func account(ctx context.Context, q *db.Queries, a db.App, own access.Own, newPerson bool) (db.User, error) {
	what := "no-access"
	if own.Allowed {
		what = cmp.Or(strings.Join(own.Roles, "-"), "no-role")
	}
	id := uuid.New()
	if !newPerson {
		id = uuid.NewSHA1(a.ID, fmt.Appendf(nil, "%t %s", own.Allowed, strings.Join(own.Roles, ",")))
		u, err := q.LockUser(ctx, id)
		if err == nil {
			return u, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return db.User{}, rpc.Internal(err, "load user")
		}
	}

	username, err := auth.FreeUsername(ctx, q, a.Name+"-"+what)
	if err != nil {
		return db.User{}, rpc.Internal(err, "pick a username")
	}
	made, err := q.CountUsersInDomain(ctx, emailDomain)
	if err != nil {
		return db.User{}, rpc.Internal(err, "count test accounts")
	}
	u, err := q.CreateTestUser(ctx, db.CreateTestUserParams{
		ID: id, Name: names[made%int64(len(names))], Username: username, Email: username + "@" + emailDomain,
	})
	if err != nil {
		if dup := auth.DuplicateError(err); dup != nil {
			return db.User{}, dup
		}
		return db.User{}, rpc.Internal(err, "create user")
	}
	if err := audit.Record(ctx, q, audit.Entry{
		Action:     audit.UserCreate,
		TargetType: audit.TargetUser,
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    map[string]any{"email": u.Email, "test account": true},
	}); err != nil {
		return db.User{}, rpc.Internal(err, "record audit entry")
	}
	return u, nil
}
