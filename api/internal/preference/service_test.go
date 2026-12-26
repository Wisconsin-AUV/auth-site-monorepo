package preference

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
)

func TestMyPreferences(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	q, s := db.New(pool), NewService(pool)

	key := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")
	u, err := q.CreateUser(t.Context(), db.CreateUserParams{Name: "Josh Giddey", Username: key[:20], Email: key + "@wisc.edu"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = q.DeleteUser(context.Background(), u.ID) })
	ctx := auth.WithSession(t.Context(), auth.Session{User: u})

	small, large := Choice{"small", "Small"}, Choice{"large", "Large"}
	newApp := func(name string, open bool, list ...Preference) {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(t.Context(), `INSERT INTO apps (name, open) VALUES ($1, $2) RETURNING id`, name, open).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM apps WHERE id = $1`, id) })
		list, err := Clean(list)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Replace(t.Context(), q.WithTx(tx), id, list); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	size := Preference{Key: key, Label: "Text size", Type: field.Choice, Choices: []Choice{small}, Default: json.RawMessage(`"small"`)}
	newApp("a "+key, true, size)
	size.Choices = []Choice{small, large}
	newApp("b "+key, true, size)
	hidden := Preference{Key: key + "_hidden", Label: "Hidden", Type: field.Boolean}
	newApp("c "+key, false, hidden)
	newApp("d "+key, false, hidden)
	alone := Preference{Key: key + "_alone", Label: "Play sounds", Type: field.Boolean}
	newApp("e "+key, true, alone)

	mine := func(key string) *authv1.MyPreference {
		t.Helper()
		res, err := s.ListMyPreferences(ctx, &authv1.ListMyPreferencesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if first := res.GetPreferences()[0].GetPreference().GetKey(); first != "theme" {
			t.Errorf("%s comes before the theme", first)
		}
		for _, p := range res.GetPreferences() {
			if p.GetPreference().GetKey() == key {
				return p
			}
		}
		return nil
	}
	set := func(key, value string, want connect.Code) {
		t.Helper()
		_, err := s.SetMyPreference(ctx, &authv1.SetMyPreferenceRequest{Key: key, Value: value})
		if got := connect.CodeOf(err); (err != nil || want != 0) && got != want {
			t.Errorf("set %s to %q: %v, want %v", key, value, err, want)
		}
	}

	if p := mine(key); len(p.GetApps()) != 2 || len(p.GetPreference().GetChoices()) != 2 || p.GetPreference().GetDefaultValue() != "small" || p.GetValue() != "" {
		t.Errorf("before picking: %v", p)
	}
	set(key, "large", 0)
	set(key, "huge", connect.CodeInvalidArgument)
	if got := mine(key).GetValue(); got != "large" {
		t.Errorf("value = %q", got)
	}
	set(key, "", 0)
	if got := mine(key).GetValue(); got != "" {
		t.Errorf("value = %q after clearing it", got)
	}
	set("theme", "dark", 0)
	if got := mine("theme").GetValue(); got != "dark" {
		t.Errorf("theme = %q", got)
	}
	if mine(hidden.Key) != nil {
		t.Error("shows a preference of an app they can't use")
	}
	set(hidden.Key, "true", connect.CodeNotFound)
	if mine(alone.Key) != nil {
		t.Error("shows a preference that only one app has")
	}
	newApp("f "+key, true, alone)
	if mine(alone.Key) == nil {
		t.Error("doesn't show a preference once a second app has it")
	}
}
