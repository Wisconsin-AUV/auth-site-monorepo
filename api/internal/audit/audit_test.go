package audit

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

func TestRolledBackChangeLeavesNoEntry(t *testing.T) {
	url := os.Getenv("AUTH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	action := "test.rollback." + uuid.NewString()
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM audit_log WHERE action = $1`, action) })

	count := func() int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, commit := range []bool{false, true} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := Record(ctx, db.New(tx), Entry{Action: action}); err != nil {
			t.Fatal(err)
		}
		if commit {
			err = tx.Commit(ctx)
		} else {
			err = tx.Rollback(ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 1 {
		t.Errorf("%d entries after one rollback and one commit, want 1", n)
	}
}

func TestListLinksOnlyUsersWhoStillExist(t *testing.T) {
	url := os.Getenv("AUTH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	name := "giddey-" + uuid.NewString()[:8]
	var id uuid.UUID
	err = pool.QueryRow(ctx, `INSERT INTO users (name, username, email) VALUES ('Josh Giddey', $1, $1 || '@wisc.edu') RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM audit_log WHERE target_id = $1`, id.String())
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id)
	})
	if err := Record(ctx, db.New(pool), Entry{Action: "test.link", TargetType: TargetUser, TargetID: id.String(), TargetName: "Josh Giddey"}); err != nil {
		t.Fatal(err)
	}

	target := func() *authv1.Profile {
		t.Helper()
		res, err := NewService(pool).ListAuditLog(ctx, &authv1.ListAuditLogRequest{TargetType: TargetUser, TargetId: id.String()})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.GetEntries()) != 1 {
			t.Fatalf("%d entries, want 1", len(res.GetEntries()))
		}
		return res.GetEntries()[0].GetTargetUser()
	}
	if got := target().GetId(); got != id.String() {
		t.Errorf("target user %q, want %q", got, id)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if got := target(); got != nil {
		t.Errorf("target user %v after the account was deleted, want none", got)
	}
}
