// Package testaccount signs developers in as made-up people with any role in
// the app they're working on, without a password.
package testaccount

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

// Service must only be served on localhost.
type Service struct {
	authv1connect.UnimplementedTestAccountServiceHandler
	pool *pgxpool.Pool
	opts Options
}

type Options struct {
	Cookies auth.Cookies
	// SignInURL and AccountURL are the addresses of this server's two sites.
	SignInURL  string
	AccountURL string
}

func NewService(pool *pgxpool.Pool, opts Options) *Service {
	return &Service{pool: pool, opts: opts}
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
		roles, err := currentRoles(ctx, q, a)
		if err != nil {
			return err
		}
		for _, r := range roles {
			out.Roles = append(out.Roles, access.RoleProto(r))
		}
		return nil
	})
}

func (s *Service) SignInAsTestAccount(ctx context.Context, req *authv1.SignInAsTestAccountRequest) (*authv1.SignInAsTestAccountResponse, error) {
	own := ownAccess(req.GetAccess().GetAllowed(), req.GetAccess().GetRoleKeys())
	err := rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		a, err := signingInTo(ctx, q, req.GetRequestId())
		if err != nil {
			return err
		}
		_, cookie, err := s.signIn(ctx, q, a, own, person{fresh: req.GetNewPerson()})
		if err != nil {
			return err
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

func ownAccess(allowed bool, roles []string) access.Own {
	own := access.Own{Allowed: allowed}
	if allowed {
		own.Roles = slices.Compact(slices.Sorted(slices.Values(roles)))
	}
	return own
}

// signIn starts a session as who, with own access to a, which must be locked.
func (s *Service) signIn(ctx context.Context, q *db.Queries, a db.App, own access.Own, who person) (db.User, *http.Cookie, error) {
	u, err := account(ctx, q, a, own, who)
	if err != nil {
		return db.User{}, nil, err
	}
	if u.Disabled {
		return db.User{}, nil, connect.NewError(connect.CodePermissionDenied,
			fmt.Errorf("the test account %s is deactivated. Reactivate it in the admin panel, or sign in as someone new", u.Username))
	}
	// The account may have had other access since it was made.
	changed, err := access.SetOwn(ctx, q, a, u, &own)
	if err != nil {
		return db.User{}, nil, serviceError(err, "set access")
	}
	if changed {
		if err := access.EndLost(ctx, q); err != nil {
			return db.User{}, nil, err
		}
	}
	// No method, so apps aren't told that a password was used.
	cookie, err := s.opts.Cookies.StartSession(ctx, q, u.ID, "")
	if err != nil {
		return db.User{}, nil, rpc.Internal(err, "start session")
	}
	return u, cookie, nil
}

// serviceError keeps an error that is already meant for the caller.
func serviceError(err error, action string) error {
	var known *connect.Error
	if errors.As(err, &known) {
		return err
	}
	return rpc.Internal(err, action)
}

// person is who to sign in as. The zero value is whoever usually has the access
// asked for.
type person struct {
	// username is a test account's, or a player's who doesn't have one yet.
	username string
	fresh    bool
}

// isTest reports whether u is a test account. Theirs are the only IDs worked
// out from something (version 5), since a real account's is random (version 4).
// Checking this keeps anyone from being signed in to a real account, whatever
// its username or email.
func isTest(u db.User) bool { return u.ID.Version() == 5 }

func newID(app db.App) uuid.UUID {
	random := uuid.New()
	return uuid.NewSHA1(app.ID, random[:])
}

// account finds or makes the account for who in a, which must be locked.
func account(ctx context.Context, q *db.Queries, a db.App, own access.Own, who person) (db.User, error) {
	if who.username != "" {
		return named(ctx, q, a, who.username)
	}
	id := newID(a)
	if !who.fresh {
		id = uuid.NewSHA1(a.ID, fmt.Appendf(nil, "%t %s", own.Allowed, strings.Join(own.Roles, ",")))
		u, err := q.LockUser(ctx, id)
		if err == nil {
			return u, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return db.User{}, rpc.Internal(err, "load user")
		}
	}
	used, err := q.ListUsedNames(ctx, players)
	if err != nil {
		return db.User{}, rpc.Internal(err, "list used names")
	}
	name := pickPlayer(used)
	username, err := auth.FreeUsername(ctx, q, playerUsername(name))
	if err != nil {
		return db.User{}, rpc.Internal(err, "pick a username")
	}
	return create(ctx, q, id, name, username)
}

// named finds the test account called username, or makes it if that's a player.
func named(ctx context.Context, q *db.Queries, a db.App, username string) (db.User, error) {
	username = playerUsername(username)
	u, err := q.GetUserByLogin(ctx, username)
	if errors.Is(err, pgx.ErrNoRows) {
		i := slices.IndexFunc(players, func(p string) bool { return playerUsername(p) == username })
		if i < 0 {
			return db.User{}, connect.NewError(connect.CodeNotFound,
				fmt.Errorf("there's no test account or player called %q", username))
		}
		return create(ctx, q, newID(a), players[i], username)
	}
	if err != nil {
		return db.User{}, rpc.Internal(err, "load user")
	}
	if !isTest(u) {
		return db.User{}, connect.NewError(connect.CodePermissionDenied,
			fmt.Errorf("%s isn't a test account, so signing in to it takes its password", username))
	}
	if u, err = q.LockUser(ctx, u.ID); err != nil {
		return db.User{}, rpc.DBError(err, "user")
	}
	return u, nil
}

func create(ctx context.Context, q *db.Queries, id uuid.UUID, name, username string) (db.User, error) {
	u, err := q.CreateTestUser(ctx, db.CreateTestUserParams{
		ID: id, Name: name, Username: username, Email: username + "@" + emailDomain,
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
