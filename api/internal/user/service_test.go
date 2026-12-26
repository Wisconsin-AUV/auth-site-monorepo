package user

import (
	"context"
	"os"
	"slices"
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

func testUser(t *testing.T, pool *pgxpool.Pool) db.User {
	t.Helper()
	q := db.New(pool)
	name := uniq()
	u, err := q.CreateUser(t.Context(), db.CreateUserParams{Name: name, Username: name, Email: name + "@wisc.edu"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = q.DeleteUser(context.Background(), u.ID) })
	return u
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAdminRemovesPasskey(t *testing.T) {
	pool := testPool(t)
	q := db.New(pool)
	s := NewService(pool, nil)
	admin, u, other := testUser(t, pool), testUser(t, pool), testUser(t, pool)
	p, err := q.CreatePasskey(t.Context(), db.CreatePasskeyParams{
		UserID: u.ID, CredentialID: []byte(uniq()), PublicKey: []byte{}, Transports: []string{"usb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	list := func() []*authv1.Passkey {
		res, err := s.ListUserPasskeys(t.Context(), &authv1.ListUserPasskeysRequest{UserId: u.ID.String()})
		if err != nil {
			t.Fatal(err)
		}
		return res.GetPasskeys()
	}
	if got := list(); len(got) != 1 || got[0].GetKind() != authv1.PasskeyKind_PASSKEY_KIND_SECURITY_KEY {
		t.Fatalf("passkeys = %v", got)
	}

	ctx := auth.WithUser(t.Context(), admin)
	if _, err := s.RemoveUserPasskey(ctx, &authv1.RemoveUserPasskeyRequest{UserId: other.ID.String(), PasskeyId: p.ID.String()}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("removed through another account: err = %v", err)
	}
	if _, err := s.RemoveUserPasskey(ctx, &authv1.RemoveUserPasskeyRequest{UserId: u.ID.String(), PasskeyId: p.ID.String()}); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 0 {
		t.Errorf("passkeys = %v", got)
	}
	if n := count(t, pool, `SELECT count(*) FROM audit_log WHERE action = 'user.passkey_remove' AND actor = $1 AND target_id = $2 AND details->>'passkey' = 'Security key'`, admin.ID, u.ID.String()); n != 1 {
		t.Errorf("%d audit entries", n)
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

type resets struct{ notified []uuid.UUID }

func (*resets) SendPasswordReset(context.Context, *db.Queries, db.User) error { return nil }
func (r *resets) NotifyPasswordSet(_ context.Context, u db.User) {
	r.notified = append(r.notified, u.ID)
}

func TestSettingAPasswordTellsItsOwner(t *testing.T) {
	pool := testPool(t)
	u := testUser(t, pool)
	r := &resets{}
	s := NewService(pool, r)
	for _, tt := range []struct {
		id, password string
		want         []uuid.UUID
	}{
		{u.ID.String(), "weak", nil},
		{uuid.NewString(), "Correct-Horse-9", nil},
		{u.ID.String(), "Correct-Horse-9", []uuid.UUID{u.ID}},
	} {
		_, err := s.SetUserPassword(t.Context(), &authv1.SetUserPasswordRequest{Id: tt.id, Password: tt.password})
		if (err == nil) != (tt.want != nil) || !slices.Equal(r.notified, tt.want) {
			t.Errorf("SetUserPassword(%s, %s): told %v, want %v: %v", tt.id, tt.password, r.notified, tt.want, err)
		}
	}
}
