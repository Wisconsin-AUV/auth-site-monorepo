package user

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

// testSession starts a session for u and returns its ID and token hash.
func testSession(t *testing.T, pool *pgxpool.Pool, u db.User, lastSeen string) (uuid.UUID, []byte) {
	t.Helper()
	hash := []byte(uniq())
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `
		INSERT INTO sessions (token_hash, user_id, expires_at, ip, last_seen_at)
		VALUES ($1, $2, now() + interval '1 day', '10.0.0.1', now() - $3::interval) RETURNING id`,
		hash, u.ID, lastSeen).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, hash
}

func withSession(ctx context.Context, u db.User, hash []byte) context.Context {
	return auth.WithSession(ctx, auth.Session{User: u, TokenHash: hash})
}

func TestDeactivateUser(t *testing.T) {
	pool := testPool(t)
	s := NewService(pool, nil)
	admin := testAdmin(t, pool)
	u := testUser(t, pool)
	_, hash := testSession(t, pool, u, "0")

	_, err := s.DeactivateUser(auth.WithUser(t.Context(), admin), &authv1.DeactivateUserRequest{Id: admin.ID.String()})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("deactivating yourself: err = %v", err)
	}

	res, err := s.DeactivateUser(auth.WithUser(t.Context(), admin), &authv1.DeactivateUserRequest{Id: u.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if !res.GetUser().GetDisabled() || res.GetSessionsEnded() != 1 {
		t.Errorf("response = %v", res)
	}
	if _, err := auth.LookupSessions(db.New(pool))(t.Context(), hash); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("session still works: %v", err)
	}
}

func TestRevokeMySession(t *testing.T) {
	pool := testPool(t)
	s := NewSessionService(pool)
	me := testUser(t, pool)
	other := testUser(t, pool)
	_, current := testSession(t, pool, me, "0")
	laptop, _ := testSession(t, pool, me, "0")
	theirs, _ := testSession(t, pool, other, "0")
	ctx := withSession(t.Context(), me, current)

	list, err := s.ListMySessions(ctx, &authv1.ListMySessionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var currents int
	for _, sess := range list.GetSessions() {
		if sess.GetUser().GetId() != me.ID.String() {
			t.Errorf("listed someone else's session")
		}
		if sess.GetCurrent() {
			currents++
		}
	}
	if len(list.GetSessions()) != 2 || currents != 1 {
		t.Errorf("sessions = %d, current = %d", len(list.GetSessions()), currents)
	}

	_, err = s.RevokeMySession(ctx, &authv1.RevokeMySessionRequest{Id: theirs.String()})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("revoking someone else's: err = %v", err)
	}
	if count(t, pool, `SELECT count(*) FROM sessions WHERE id = $1`, theirs) != 1 {
		t.Error("revoked someone else's session")
	}

	for _, sess := range list.GetSessions() {
		if sess.GetCurrent() {
			_, err := s.RevokeMySession(ctx, &authv1.RevokeMySessionRequest{Id: sess.GetId()})
			if connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Errorf("revoking the current session: err = %v", err)
			}
		}
	}
	if count(t, pool, `SELECT count(*) FROM sessions WHERE token_hash = $1`, current) != 1 {
		t.Error("revoked the current session")
	}

	if _, err := s.RevokeMySession(ctx, &authv1.RevokeMySessionRequest{Id: laptop.String()}); err != nil {
		t.Fatal(err)
	}
	if count(t, pool, `SELECT count(*) FROM sessions WHERE id = $1`, laptop) != 0 {
		t.Error("session not revoked")
	}
	if count(t, pool, `SELECT count(*) FROM audit_log WHERE action = 'session.revoke' AND actor = $1`, me.ID) != 1 {
		t.Error("revoke not audited")
	}
}

func TestSessionLastSeenIsThrottled(t *testing.T) {
	pool := testPool(t)
	u := testUser(t, pool)
	lookup := auth.LookupSessions(db.New(pool))
	for _, tt := range []struct {
		lastSeen string
		wantIP   string
	}{
		{"1 minute", "10.0.0.1"},
		{"10 minutes", "10.0.0.2"},
	} {
		id, hash := testSession(t, pool, u, tt.lastSeen)
		if _, err := lookup(auth.WithClientIP(t.Context(), "10.0.0.2"), hash); err != nil {
			t.Fatal(err)
		}
		var ip string
		if err := pool.QueryRow(t.Context(), `SELECT ip FROM sessions WHERE id = $1`, id).Scan(&ip); err != nil {
			t.Fatal(err)
		}
		if ip != tt.wantIP {
			t.Errorf("seen %s ago: ip = %s, want %s", tt.lastSeen, ip, tt.wantIP)
		}
	}
}
