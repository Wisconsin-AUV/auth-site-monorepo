package user

import (
	"context"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("AUTH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func uniq() string {
	return "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
}

func createUser(t *testing.T, pool *pgxpool.Pool, admin bool) db.User {
	t.Helper()
	q := db.New(pool)
	name := uniq()
	u, err := q.CreateUser(t.Context(), db.CreateUserParams{Name: name, Username: name, Email: name + "@wisc.edu", Admin: admin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = q.DeleteUser(context.Background(), u.ID) })
	return u
}

func testUser(t *testing.T, pool *pgxpool.Pool) db.User {
	t.Helper()
	return createUser(t, pool, false)
}

func testAdmin(t *testing.T, pool *pgxpool.Pool) db.User {
	t.Helper()
	return createUser(t, pool, true)
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUpdateUserAdmin(t *testing.T) {
	pool := testPool(t)
	s := NewService(pool, nil)
	me, u := testAdmin(t, pool), testUser(t, pool)
	ctx := auth.WithUser(t.Context(), me)
	yes, no := true, false

	_, err := s.UpdateUser(ctx, &authv1.UpdateUserRequest{Id: me.ID.String(), Admin: &no})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("removing your own admin access: err = %v", err)
	}
	// Saving the same value twice is one change.
	for range 2 {
		res, err := s.UpdateUser(ctx, &authv1.UpdateUserRequest{Id: u.ID.String(), Admin: &yes})
		if err != nil {
			t.Fatal(err)
		}
		if !res.GetUser().GetAdmin() {
			t.Error("user is not an admin")
		}
	}
	n := count(t, pool, `
		SELECT count(*) FROM audit_log
		WHERE action = 'user.admin' AND actor = $1 AND target_id = $2 AND details = '{"from": false, "to": true}'`, me.ID, u.ID.String())
	if n != 1 {
		t.Errorf("%d audit entries, want 1", n)
	}
}

func TestListUsersShowsSignInMethods(t *testing.T) {
	pool := testPool(t)
	q := db.New(pool)
	plain, both := testUser(t, pool), testUser(t, pool)
	if err := q.SetPassword(t.Context(), db.SetPasswordParams{UserID: both.ID, Hash: "hash"}); err != nil {
		t.Fatal(err)
	}
	if err := q.AddIdentity(t.Context(), db.AddIdentityParams{Provider: "slack", Subject: uniq(), UserID: both.ID}); err != nil {
		t.Fatal(err)
	}
	testSession(t, pool, both, "0")

	res, err := NewService(pool, nil).ListUsers(t.Context(), &authv1.ListUsersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, u := range res.GetUsers() {
		var want bool
		switch u.GetId() {
		case plain.ID.String():
		case both.ID.String():
			want = true
		default:
			continue
		}
		seen++
		if u.GetHasPassword() != want || u.GetSlackLinked() != want || (u.GetActiveSessions() == 1) != want {
			t.Errorf("user = %v, want sign-in methods and a session: %v", u, want)
		}
	}
	if seen != 2 {
		t.Errorf("listed %d of 2 users", seen)
	}
}
