package main

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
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

// systemEntry returns the details of the one entry with action on u, which
// must have no actor.
func systemEntry(t *testing.T, pool *pgxpool.Pool, action string, u db.User) map[string]any {
	t.Helper()
	var raw []byte
	err := pool.QueryRow(t.Context(), `
		SELECT details FROM audit_log
		WHERE action = $1 AND target_id = $2 AND actor IS NULL AND actor_name = ''`, action, u.ID.String()).Scan(&raw)
	if err != nil {
		t.Fatalf("no %s entry from System: %v", action, err)
	}
	var details map[string]any
	if err := json.Unmarshal(raw, &details); err != nil {
		t.Fatal(err)
	}
	return details
}

func TestParseCreate(t *testing.T) {
	want := newUser{profile: auth.Profile{Name: "Victor Wembanyama", Username: "wemby", Email: "wemby@wisc.edu"}, admin: true, attributes: []string{"graduation_year=2027", "motto=a=b"}}
	for _, args := range [][]string{
		{"Wemby@wisc.edu", "--name", "Victor Wembanyama", "--username", "wemby", "--admin", "--set", "graduation_year=2027", "--set", "motto=a=b"},
		{"--name=Victor Wembanyama", "--set=graduation_year=2027", "--admin", "wemby@wisc.edu", "--username=Wemby", "--set=motto=a=b"},
	} {
		if got, err := parseCreate(args); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("parseCreate(%q) = %+v, %v", args, got, err)
		}
	}
	for _, args := range [][]string{
		{},
		{"--name", "Wemby", "--username", "wemby"},
		{"wemby@wisc.edu", "--username", "wemby"},
		{"wemby@wisc.edu", "--name", "Wemby"},
		{"wemby@wisc.edu", "--name", "Wemby", "--username", "wemby", "extra"},
		{"wemby@wisc.edu", "--name", "Wemby", "--username", "wemby", "--set", "graduation_year"},
		{"wemby@wisc.edu", "--name", "Wemby", "--username", "wemby", "--password", "Correct-Horse-9"},
	} {
		if got, err := parseCreate(args); err == nil {
			t.Errorf("parseCreate(%q) = %+v, want an error", args, got)
		}
	}
}

func TestCreateUser(t *testing.T) {
	pool := testPool(t)
	q := db.New(pool)
	name := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	n := newUser{profile: auth.Profile{Name: "Wemby", Username: name, Email: name + "@example.com"}, admin: true}
	a, err := q.CreateAttribute(t.Context(), db.CreateAttributeParams{Key: name, Label: "Graduation year " + name, Type: "number", Choices: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = q.DeleteAttribute(context.Background(), a.ID) })
	const password = "Correct-Horse-9"

	if _, err := createUser(t.Context(), pool, n, "weak"); err == nil {
		t.Fatal("accepted a weak password")
	}
	for _, set := range []string{name + "=soon", "not_" + name + "=2027"} {
		n.attributes = []string{set}
		if _, err := createUser(t.Context(), pool, n, password); err == nil {
			t.Fatalf("accepted --set %s", set)
		}
	}
	n.attributes = []string{name + "=2027"}
	u, err := createUser(t.Context(), pool, n, password)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = q.DeleteUser(context.Background(), u.ID) })
	if admin, err := q.IsAdmin(t.Context(), u.ID); err != nil || !admin || !u.EmailVerifiedAt.Valid {
		t.Errorf("user = %+v, admin = %v, %v, want a verified admin", u, admin, err)
	}
	if values, err := q.ListUserAttributes(t.Context(), pgtype.UUID{Bytes: u.ID, Valid: true}); err != nil || len(values) != 1 || string(values[0].Value) != "2027" {
		t.Errorf("attributes = %v, %v", values, err)
	}
	hash, err := q.GetPasswordHash(t.Context(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := auth.CheckPassword(hash, password); err != nil || !ok {
		t.Error("the password doesn't work")
	}
	if d := systemEntry(t, pool, "user.create", u); d["email"] != u.Email || d["admin"] != true || strings.Contains(d["email"].(string), password) {
		t.Errorf("audit details = %v", d)
	}

	if _, err := createUser(t.Context(), pool, n, password); err == nil || !strings.Contains(err.Error(), "username is taken") {
		t.Errorf("same username again: err = %v", err)
	}
}

func TestSetRolePromotesAndAudits(t *testing.T) {
	pool := testPool(t)
	ctx := t.Context()
	q := db.New(pool)
	name := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	u, err := q.CreateUser(ctx, db.CreateUserParams{Name: name, Username: name, Email: name + "@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = q.DeleteUser(context.Background(), u.ID) })

	if _, _, err := setRole(ctx, pool, "nobody-"+name+"@example.com", "admin"); err == nil {
		t.Fatal("promoted a user that doesn't exist")
	}
	// Typed the way people type emails, not how they're stored.
	login := "  " + strings.ToUpper(u.Email) + " "
	for _, wantChange := range []bool{true, false} {
		_, changed, err := setRole(ctx, pool, login, "admin")
		if err != nil {
			t.Fatal(err)
		}
		if admin, err := q.IsAdmin(ctx, u.ID); err != nil || !admin || changed != wantChange {
			t.Fatalf("admin = %v, %v, changed = %v, want true and %v", admin, err, changed, wantChange)
		}
	}
	if d := systemEntry(t, pool, "user.access", u); d["from"] != "no setting" || d["to"] != "admin" {
		t.Errorf("audit details = %v", d)
	}
}

func TestParseCreateApp(t *testing.T) {
	want := app.Settings{
		Name:        "Krill",
		SignInURIs:  []string{"https://a.example/cb", "https://b.example/cb"},
		SignOutURIs: []string{"https://a.example/"},
		RequirePKCE: true,
	}
	got, err := parseCreateApp([]string{
		"Krill", "--redirect-uri", "https://a.example/cb", "--redirect-uri=https://b.example/cb", "--logout-uri", "https://a.example/",
	})
	if err != nil || got.asJSON || got.open || !reflect.DeepEqual(got.settings, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err = parseCreateApp([]string{"--no-pkce", "--open", "--json", "Krill"}); err != nil || !got.asJSON || !got.open || got.settings.RequirePKCE {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, args := range [][]string{{}, {"--json"}, {"Krill", "extra"}, {"Krill", "--secret", "x"}} {
		if _, err := parseCreateApp(args); err == nil {
			t.Errorf("%q: want an error", args)
		}
	}
}

func TestCreateAppAuditsWithoutTheSecret(t *testing.T) {
	pool := testPool(t)
	a, secret, err := app.Create(t.Context(), pool, app.Settings{Name: "Krill", SignInURIs: []string{"https://a.example/cb"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM apps WHERE id = $1`, a.ID) })
	var entry string
	err = pool.QueryRow(t.Context(), `DELETE FROM audit_log WHERE action = 'app.create' AND target_id = $1 RETURNING details::text`, a.ID.String()).Scan(&entry)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(entry, "https://a.example/cb") || strings.Contains(entry, secret) {
		t.Errorf("details = %s", entry)
	}
}
