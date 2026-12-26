package settings

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

func testStore(t *testing.T, env map[string]string) (*Store, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("AUTH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	clear := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM settings`)
		_, _ = pool.Exec(context.Background(), `DELETE FROM audit_log WHERE target_type = 'setting'`)
	}
	clear()
	t.Cleanup(clear)
	if env["AUTH_DATABASE_URL"] == "" {
		env["AUTH_DATABASE_URL"] = url
	}
	env["AUTH_ENCRYPTION_KEY"] = strings.Repeat("A", 43) + "="
	s, err := Open(ctx, pool, func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func entry(s *Store, key string) Entry {
	for _, e := range s.List() {
		if e.Key == key {
			return e
		}
	}
	panic(key)
}

func TestSavedSettingAppliesAndSurvivesRestart(t *testing.T) {
	s, pool := testStore(t, map[string]string{})
	var seen []bool
	s.OnChange(func(c config.Config) { seen = append(seen, c.AllowSignup) })

	if err := s.Update(t.Context(), uuid.Nil, []Change{{Key: "AUTH_ALLOW_SIGNUP", Value: "false"}}); err != nil {
		t.Fatal(err)
	}
	if s.Config().AllowSignup || len(seen) != 2 || seen[1] {
		t.Fatalf("AllowSignup = %v, listener saw %v", s.Config().AllowSignup, seen)
	}

	reopened, err := Open(t.Context(), pool, s.env)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Config().AllowSignup {
		t.Error("saved setting was lost on restart")
	}

	if err := s.Update(t.Context(), uuid.Nil, []Change{{Key: "AUTH_ALLOW_SIGNUP", Reset: true}}); err != nil {
		t.Fatal(err)
	}
	if !s.Config().AllowSignup || entry(s, "AUTH_ALLOW_SIGNUP").Source != SourceDefault {
		t.Error("reset did not go back to the default")
	}
}

func TestSecretsAreEncryptedInTheDatabase(t *testing.T) {
	s, pool := testStore(t, map[string]string{})
	const secret = "re_a-key-for-sending-email" //nolint:gosec // made up
	stored := func() string {
		t.Helper()
		var v string
		if err := pool.QueryRow(t.Context(), `SELECT value FROM settings WHERE key = 'AUTH_RESEND_API_KEY'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	reopen := func(env config.Lookup) string {
		t.Helper()
		again, err := Open(t.Context(), pool, env)
		if err != nil {
			t.Fatal(err)
		}
		return again.Config().ResendAPIKey
	}
	if err := s.Update(t.Context(), uuid.Nil, []Change{
		{Key: "AUTH_RESEND_API_KEY", Value: secret}, {Key: "AUTH_EMAIL_FROM", Value: "auth@example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored(), secret) || s.Config().ResendAPIKey != secret || reopen(s.env) != secret {
		t.Errorf("stored %q", stored())
	}

	// One that was saved as it is gets encrypted at the next start.
	if _, err := pool.Exec(t.Context(), `UPDATE settings SET value = $1 WHERE key = 'AUTH_RESEND_API_KEY'`, secret); err != nil {
		t.Fatal(err)
	}
	if got := reopen(s.env); got != secret || strings.Contains(stored(), secret) {
		t.Errorf("read %q, stored %q", got, stored())
	}

	// With another key, the server still starts.
	if got := reopen(func(key string) (string, bool) {
		if key == "AUTH_ENCRYPTION_KEY" {
			return strings.Repeat("B", 42) + "A=", true
		}
		return s.env(key)
	}); got != "" {
		t.Errorf("read %q with the wrong key", got)
	}
}

func TestServerStartsWithoutItsSecrets(t *testing.T) {
	s, pool := testStore(t, map[string]string{"AUTH_PUBLIC_URL": "https://auth.example.com", "AUTH_ID_URL": "https://id.example.com"})
	const resend, slack = "AUTH_RESEND_API_KEY", "AUTH_SLACK_CLIENT_SECRET"
	if err := s.Update(t.Context(), uuid.Nil, []Change{
		{Key: resend, Value: "re_1"},
		{Key: "AUTH_EMAIL_FROM", Value: "auth@example.com"},
		{Key: "AUTH_EMAIL_VERIFICATION", Value: "verify"},
		{Key: "AUTH_SLACK_CLIENT_ID", Value: "id"},
		{Key: slack, Value: "secret"},
		{Key: "AUTH_SLACK_TEAM_ID", Value: "T1"},
	}); err != nil {
		t.Fatal(err)
	}
	again, err := Open(t.Context(), pool, func(key string) (string, bool) {
		if key == "AUTH_ENCRYPTION_KEY" {
			return strings.Repeat("B", 42) + "A=", true
		}
		return s.env(key)
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := again.Config()
	if cfg.SlackClientID != "" || cfg.EmailVerification != config.VerifyCode || cfg.CanEmail() {
		t.Errorf("Slack %q, verification %q, email %v", cfg.SlackClientID, cfg.EmailVerification, cfg.CanEmail())
	}
	if entry(again, resend).IsSet || entry(again, slack).IsSet {
		t.Error("a lost secret looks set")
	}

	// They can be set again one at a time.
	for key, on := range map[string]func(config.Config) bool{
		resend: config.Config.CanEmail,
		slack:  func(c config.Config) bool { return c.SlackClientID == "id" },
	} {
		if err := again.Update(t.Context(), uuid.Nil, []Change{{Key: key, Value: "new"}}); err != nil || !on(again.Config()) {
			t.Errorf("%s: %v", key, err)
		}
	}
	// A secret that was never set is still required.
	if err := again.Update(t.Context(), uuid.Nil, []Change{{Key: slack, Reset: true}}); err == nil {
		t.Error("removed the secret Slack needs")
	}
}

func TestEnvironmentWinsAndLocksTheSetting(t *testing.T) {
	s, pool := testStore(t, map[string]string{"AUTH_TEAM_NAME": "From env"})
	// A row saved before the variable was set must not apply.
	if _, err := pool.Exec(t.Context(), `INSERT INTO settings (key, value) VALUES ('AUTH_TEAM_NAME', 'Saved')`); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(t.Context(), pool, s.env)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Config().TeamName; got != "From env" {
		t.Errorf("TeamName = %q, want the environment's", got)
	}

	err = s.Update(t.Context(), uuid.Nil, []Change{{Key: "AUTH_TEAM_NAME", Value: "Panel"}})
	var fe *config.FieldError
	if !errors.As(err, &fe) || fe.Key != "AUTH_TEAM_NAME" {
		t.Errorf("err = %v, want a field error on AUTH_TEAM_NAME", err)
	}
}

func TestEnvOnlySettingsCantBeSaved(t *testing.T) {
	s, pool := testStore(t, map[string]string{})
	for _, key := range []string{"AUTH_DATABASE_URL", "AUTH_S3_SECRET_KEY", "AUTH_PUBLIC_URL"} {
		if err := s.Update(t.Context(), uuid.Nil, []Change{{Key: key, Value: "x"}}); err == nil {
			t.Errorf("%s was saved", key)
		}
	}
	// Nor does a row that got in some other way change where the API connects.
	if _, err := pool.Exec(t.Context(), `INSERT INTO settings (key, value) VALUES ('AUTH_S3_BUCKET', 'other')`); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(t.Context(), pool, s.env)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Config().S3Bucket; got != "auth" {
		t.Errorf("S3Bucket = %q, want auth", got)
	}
}

func TestInvalidChangesApplyNothing(t *testing.T) {
	s, pool := testStore(t, map[string]string{"AUTH_PUBLIC_URL": "https://auth.example.com", "AUTH_ID_URL": "https://id.example.com"})

	// Verification codes need a way to send them, so the team name in the
	// same save must not stick either.
	err := s.Update(t.Context(), uuid.Nil, []Change{
		{Key: "AUTH_TEAM_NAME", Value: "New team"},
		{Key: "AUTH_EMAIL_VERIFICATION", Value: "verify"},
	})
	var fe *config.FieldError
	if !errors.As(err, &fe) || fe.Key != "AUTH_RESEND_API_KEY" {
		t.Fatalf("err = %v, want a field error on AUTH_RESEND_API_KEY", err)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM settings`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 || s.Config().TeamName == "New team" {
		t.Errorf("a rejected save left %d rows and team %q", n, s.Config().TeamName)
	}

	err = s.Update(t.Context(), uuid.Nil, []Change{{Key: "AUTH_BACKUP_KEEP", Value: "three"}})
	if !errors.As(err, &fe) || fe.Key != "AUTH_BACKUP_KEEP" {
		t.Errorf("err = %v, want a field error on AUTH_BACKUP_KEEP", err)
	}
}

func TestSecretsAreNeverListed(t *testing.T) {
	s, _ := testStore(t, map[string]string{"AUTH_PUBLIC_URL": "https://auth.example.com", "AUTH_ID_URL": "https://id.example.com"})
	err := s.Update(t.Context(), uuid.Nil, []Change{
		{Key: "AUTH_RESEND_API_KEY", Value: "re_secret"},
		{Key: "AUTH_EMAIL_FROM", Value: "Wisconsin AUV <noreply@example.com>"},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := entry(s, "AUTH_RESEND_API_KEY")
	if e.Value != "" || !e.IsSet {
		t.Errorf("secret entry = %+v", e)
	}
	if s.Config().ResendAPIKey != "re_secret" {
		t.Error("secret was not applied")
	}
}

func TestSecretChangesAreAuditedWithoutTheirValue(t *testing.T) {
	s, pool := testStore(t, map[string]string{"AUTH_PUBLIC_URL": "https://auth.example.com", "AUTH_ID_URL": "https://id.example.com"})
	for _, changes := range [][]Change{
		{{Key: "AUTH_RESEND_API_KEY", Value: "re_secret"}, {Key: "AUTH_EMAIL_FROM", Value: "Wisconsin AUV <noreply@example.com>"}},
		{{Key: "AUTH_RESEND_API_KEY", Reset: true}},
	} {
		if err := s.Update(t.Context(), uuid.Nil, changes); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := pool.Query(t.Context(), `SELECT target_id, details::text FROM audit_log WHERE action = 'setting.update' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var key, details string
		if err := rows.Scan(&key, &details); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(details, "re_secret") {
			t.Errorf("%s entry has the secret: %s", key, details)
		}
		if key == "AUTH_EMAIL_FROM" && !strings.Contains(details, "noreply@example.com") {
			t.Errorf("%s entry is missing the new value: %s", key, details)
		}
		got = append(got, key)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"AUTH_RESEND_API_KEY", "AUTH_EMAIL_FROM", "AUTH_RESEND_API_KEY"}; !slices.Equal(got, want) {
		t.Errorf("audited %v, want %v", got, want)
	}
}
