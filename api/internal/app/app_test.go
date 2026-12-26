package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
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
	return pool
}

func testApp(t *testing.T, pool *pgxpool.Pool) (a db.App, secret string) {
	t.Helper()
	a, secret, err := Create(t.Context(), pool, Settings{Name: "Krill", SignInURIs: []string{"https://krill.example.com/cb"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.New(pool).DeleteApp(context.Background(), a.ID) })
	return a, secret
}

func wantCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != want {
		t.Errorf("err = %v, want %v", err, want)
	}
}

func auditCount(t *testing.T, pool *pgxpool.Pool, action string, a db.App) int {
	t.Helper()
	var n int
	err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, a.ID.String()).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRedirectURIs(t *testing.T) {
	for uri, ok := range map[string]bool{
		"https://krill.example.com/callback":      true,
		"https://krill.example.com/callback?x=1":  true,
		"http://localhost:3002/callback":          true,
		"http://127.0.0.1/callback":               true,
		"http://krill.example.com/callback":       false,
		"http://localhost.evil.example/callback":  false,
		"https://*.example.com/callback":          false,
		"https://krill.example.com/callback#x":    false,
		"https://krill.example.com@evil.example/": false,
		"krill://callback":                        false,
		"javascript:alert(1)":                     false,
		"/callback":                               false,
		"":                                        false,
	} {
		if err := checkRedirectURI(uri); (err == nil) != ok {
			t.Errorf("%q: err = %v", uri, err)
		}
	}
}

// An icon is shown to everyone, so it can only be a picture.
func TestIcons(t *testing.T) {
	encode := func(raw string) string { return base64.StdEncoding.EncodeToString([]byte(raw)) }
	png := encode("\x89PNG\r\n\x1a\nrest of it")
	for icon, ok := range map[string]bool{
		"":                                  true,
		"data:image/png;base64," + png:      true,
		"data:image/jpeg;base64," + png:     false,
		"data:image/png;base64,not base64!": false,
		"data:image/svg+xml;base64," + encode("<svg onload=alert(1)>"):                      false,
		"data:text/html;base64," + encode("<script>alert(1)</script>"):                      false,
		"https://evil.example/track.png":                                                    false,
		"data:image/png;base64," + encode("\x89PNG\r\n\x1a\n"+strings.Repeat("x", maxIcon)): false,
	} {
		if err := checkIcon(icon); (err == nil) != ok {
			t.Errorf("%.60q: err = %v", icon, err)
		}
	}
}

func TestAppsSendTheirRoles(t *testing.T) {
	pool := testPool(t)
	a, secret := testApp(t, pool)
	_, otherSecret := testApp(t, pool)
	h := RolesHandler(pool)
	send := func(id, secret, body string) int {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/app/roles", strings.NewReader(body))
		r.SetBasicAuth(id, secret)
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code
	}
	// roles lists them in order, with - for a removed one.
	roles := func() string {
		t.Helper()
		rows, err := pool.Query(t.Context(), `SELECT CASE WHEN removed_at IS NULL THEN key ELSE '-' || key END
			FROM app_roles WHERE app_id = $1 ORDER BY removed_at IS NOT NULL, position`, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var keys []string
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				t.Fatal(err)
			}
			keys = append(keys, key)
		}
		return strings.Join(keys, " ")
	}

	const both = `{"roles": [{"key": "labeler", "label": "Labeler", "permissions": ["Label clips"]}, {"key": "admin", "label": "Admin"}]}`
	id := a.ID.String()
	for _, tt := range []struct {
		name, id, secret, body string
		status                 int
		roles                  string
		// audited is how many changes are on record afterwards.
		audited int
	}{
		{"wrong secret", id, "wrong", both, 401, "", 0},
		{"another app's secret", id, otherSecret, both, 401, "", 0},
		{"no such app", uuid.NewString(), secret, both, 401, "", 0},
		{"no ID", "", "", both, 401, "", 0},
		{"first time", id, secret, both, 204, "labeler admin", 1},
		{"again", id, secret, both, 204, "labeler admin", 1},
		{"empty list", id, secret, `{"roles": []}`, 400, "labeler admin", 1},
		{"no list", id, secret, `{}`, 400, "labeler admin", 1},
		{"not JSON", id, secret, `labeler`, 400, "labeler admin", 1},
		{"bad key", id, secret, `{"roles": [{"key": "a b", "label": "A"}]}`, 400, "labeler admin", 1},
		{"no label", id, secret, `{"roles": [{"key": "a"}]}`, 400, "labeler admin", 1},
		{"listed twice", id, secret, `{"roles": [{"key": "a", "label": "A"}, {"key": "a", "label": "B"}]}`, 400, "labeler admin", 1},
		{"one left out", id, secret, `{"roles": [{"key": "admin", "label": "Admin"}]}`, 204, "admin", 2},
		{"brought back", id, secret, both, 204, "labeler admin", 3},
	} {
		if status := send(tt.id, tt.secret, tt.body); status != tt.status {
			t.Errorf("%s: status = %d, want %d", tt.name, status, tt.status)
		}
		if got := roles(); got != tt.roles {
			t.Errorf("%s: roles = %q, want %q", tt.name, got, tt.roles)
		}
		if n := auditCount(t, pool, "app.roles", a); n != tt.audited {
			t.Errorf("%s: %d audit entries, want %d", tt.name, n, tt.audited)
		}
	}

	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE apps SET default_role = 'labeler' WHERE id = $1`)
	if send(id, secret, `{"roles": [{"key": "admin", "label": "Admin"}]}`); roles() != "admin -labeler" {
		t.Errorf("roles = %q, want the default role to stay", roles())
	}
	exec(`UPDATE apps SET default_role = NULL WHERE id = $1`)
	if send(id, secret, `{"roles": [{"key": "lead", "label": "Lead"}]}`); roles() != "lead" {
		t.Errorf("roles = %q, want only the new one", roles())
	}

	// Typing them by hand would be undone the next time the app starts.
	_, err := NewService(pool, "").SetAppRoles(t.Context(), &authv1.SetAppRolesRequest{Id: id})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestSecretsRotate(t *testing.T) {
	pool := testPool(t)
	q := db.New(pool)
	s := NewService(pool, "")
	a, first := testApp(t, pool)
	id := a.ID.String()
	works := func(secret string) bool { return CheckSecret(t.Context(), q, a.ID, secret) == nil }

	made, err := s.CreateAppSecret(t.Context(), &authv1.CreateAppSecretRequest{AppId: id})
	if err != nil {
		t.Fatal(err)
	}
	if !works(first) || !works(made.GetClientSecret()) {
		t.Error("both secrets should work while the app moves to the new one")
	}
	_, err = s.CreateAppSecret(t.Context(), &authv1.CreateAppSecretRequest{AppId: id})
	wantCode(t, err, connect.CodeFailedPrecondition)

	app, err := s.GetApp(t.Context(), &authv1.GetAppRequest{Id: id})
	if err != nil {
		t.Fatal(err)
	}
	old := app.GetSecrets()[0].GetId()
	if _, err := s.DeleteAppSecret(t.Context(), &authv1.DeleteAppSecretRequest{AppId: id, Id: old}); err != nil {
		t.Fatal(err)
	}
	if works(first) || !works(made.GetClientSecret()) {
		t.Error("deleted the wrong secret")
	}
	_, err = s.DeleteAppSecret(t.Context(), &authv1.DeleteAppSecretRequest{AppId: id, Id: made.GetSecret().GetId()})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestInternalAppCantBeChanged(t *testing.T) {
	pool := testPool(t)
	s := NewService(pool, "")
	list, err := s.ListApps(t.Context(), &authv1.ListAppsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.GetApps(), func(a *authv1.AppListing) bool { return a.GetApp().GetInternal() })
	id := list.GetApps()[i].GetApp().GetId()
	settings := &authv1.AppSettings{Name: "Mine", SignInUris: []string{"https://evil.example/cb"}}
	ctx := t.Context()

	_, err = s.UpdateApp(ctx, &authv1.UpdateAppRequest{Id: id, Settings: settings})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = s.DeleteApp(ctx, &authv1.DeleteAppRequest{Id: id})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = s.SetAppOpen(ctx, &authv1.SetAppOpenRequest{Id: id, Open: true, DefaultRoleKey: "admin"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = s.SetAppRoles(ctx, &authv1.SetAppRolesRequest{Id: id})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = s.CreateAppSecret(ctx, &authv1.CreateAppSecretRequest{AppId: id})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestManageApp(t *testing.T) {
	pool := testPool(t)
	q := db.New(pool)
	s := NewService(pool, "https://auth.test")
	ctx := t.Context()
	settings := &authv1.AppSettings{Name: " Krill ", Url: "https://krill.example.com", SignInUris: []string{"https://krill.example.com/cb"}}
	made, err := s.CreateApp(ctx, &authv1.CreateAppRequest{Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	id := made.GetApp().GetId()
	t.Cleanup(func() { _ = q.DeleteApp(context.Background(), uuid.MustParse(id)) })
	name := "t" + rand.Text()[:16]
	u, err := q.CreateUser(ctx, db.CreateUserParams{Name: name, Username: name, Email: name + "@wisc.edu"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = q.DeleteUser(context.Background(), u.ID) })
	mine := func() *authv1.MyApp {
		t.Helper()
		res, err := s.ListMyApps(auth.WithUser(ctx, u), &authv1.ListMyAppsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range res.GetApps() {
			if a.GetApp().GetInternal() {
				t.Error("listed this site as an app")
			}
			if a.GetApp().GetId() == id {
				return a
			}
		}
		return nil
	}

	if mine() != nil {
		t.Error("a new app is open to everyone")
	}
	roles := []*authv1.NewRole{{Key: "Viewer", Label: "Viewer"}, {Key: "GrafanaAdmin", Label: "Admin"}}
	if _, err := s.SetAppRoles(ctx, &authv1.SetAppRolesRequest{Id: id, Roles: roles}); err != nil {
		t.Fatal(err)
	}
	_, err = s.SetAppOpen(ctx, &authv1.SetAppOpenRequest{Id: id, Open: true, DefaultRoleKey: "Editor"})
	wantCode(t, err, connect.CodeInvalidArgument)
	if _, err := s.SetAppOpen(ctx, &authv1.SetAppOpenRequest{Id: id, Open: true, DefaultRoleKey: "Viewer"}); err != nil {
		t.Fatal(err)
	}
	if a := mine(); len(a.GetRoles()) != 1 || a.GetRoles()[0].GetKey() != "Viewer" {
		t.Errorf("my app = %v", a)
	}

	settings.Url = "javascript:alert(1)"
	_, err = s.UpdateApp(ctx, &authv1.UpdateAppRequest{Id: id, Settings: settings})
	wantCode(t, err, connect.CodeInvalidArgument)
	settings.Url, settings.SignOutUris = "", []string{"https://krill.example.com/"}
	for range 2 {
		if _, err := s.UpdateApp(ctx, &authv1.UpdateAppRequest{Id: id, Settings: settings}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.GetApp(ctx, &authv1.GetAppRequest{Id: id})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetApp().GetName() != "Krill" || got.GetSettings().GetUrl() != "" || len(got.GetSettings().GetSignOutUris()) != 1 ||
		!got.GetOpen() || got.GetDefaultRoleKey() != "Viewer" || len(got.GetRoles()) != 2 || len(got.GetSecrets()) != 1 {
		t.Errorf("app = %v", got)
	}
	a := db.App{ID: uuid.MustParse(id)}
	if n := auditCount(t, pool, "app.update", a); n != 1 {
		t.Errorf("%d updates audited, want 1", n)
	}

	// Its roles are in use, which mustn't keep it from being deleted.
	if _, err := s.DeleteApp(ctx, &authv1.DeleteAppRequest{Id: id}); err != nil {
		t.Fatal(err)
	}
	if mine() != nil {
		t.Error("still listed after being deleted")
	}
}

func TestAppCantFloodTheAuditLog(t *testing.T) {
	pool := testPool(t)
	a, secret := testApp(t, pool)
	h := RolesHandler(pool)
	send := func(label string) int {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/app/roles",
			strings.NewReader(`{"roles": [{"key": "labeler", "label": "`+label+`"}]}`))
		r.SetBasicAuth(a.ID.String(), secret)
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code
	}
	for i := range maxSends {
		if status := send([]string{"A", "B"}[i%2]); status != http.StatusNoContent {
			t.Fatalf("call %d: status = %d", i, status)
		}
	}
	if status := send("C"); status != http.StatusTooManyRequests {
		t.Errorf("status = %d", status)
	}
	if n := auditCount(t, pool, "app.roles", a); n != maxSends {
		t.Errorf("%d audit entries, want %d", n, maxSends)
	}
}

func TestAppsSendTheirPreferences(t *testing.T) {
	pool := testPool(t)
	a, secret := testApp(t, pool)
	other, otherSecret := testApp(t, pool)
	h := PreferencesHandler(pool)
	send := func(a db.App, secret, body string) (int, string) {
		t.Helper()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/app/preferences", strings.NewReader(body))
		r.SetBasicAuth(a.ID.String(), secret)
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code, w.Body.String()
	}
	key := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")
	list := func(fields string) string {
		return `{"preferences": [{"key": "` + key + `", "label": "Units", ` + fields + `}]}`
	}
	const metric, imperial = `{"value": "metric", "label": "Metric"}`, `{"value": "imperial", "label": "Imperial"}`
	units := list(`"type": "choice", "choices": [` + metric + `, ` + imperial + `], "default": "metric"`)

	for _, tt := range []struct {
		name, secret, body string
		status, audited    int
	}{
		{"another app's secret", otherSecret, units, 401, 0},
		{"first time", secret, units, 204, 1},
		{"again", secret, units, 204, 1},
		{"edited", secret, list(`"type": "choice", "choices": [` + metric + `, ` + imperial + `]`), 204, 2},
		{"no list", secret, `{}`, 400, 2},
		{"theme", secret, `{"preferences": [{"key": "theme", "label": "Theme", "type": "text"}]}`, 400, 2},
		{"bad key", secret, `{"preferences": [{"key": "Time format", "label": "Time format", "type": "text"}]}`, 400, 2},
		{"no type", secret, list(`"type": "color"`), 400, 2},
		{"no choices", secret, list(`"type": "choice"`), 400, 2},
		{"same choice twice", secret, list(`"type": "choice", "choices": [` + metric + `, ` + metric + `]`), 400, 2},
		{"default isn't a choice", secret, list(`"type": "choice", "choices": [` + metric + `], "default": "imperial"`), 400, 2},
		{"default is the wrong type", secret, list(`"type": "boolean", "default": "yes"`), 400, 2},
	} {
		if status, body := send(a, tt.secret, tt.body); status != tt.status {
			t.Errorf("%s: status = %d, want %d: %s", tt.name, status, tt.status, body)
		}
		if n := auditCount(t, pool, "app.preferences", a); n != tt.audited {
			t.Errorf("%s: %d audit entries, want %d", tt.name, n, tt.audited)
		}
	}

	if status, body := send(other, otherSecret, list(`"type": "number"`)); status != 409 || !strings.Contains(body, a.Name) {
		t.Errorf("another type for a key in use: %d %s", status, body)
	}
	if status, body := send(other, otherSecret, list(`"type": "choice", "choices": [`+imperial+`]`)); status != 204 {
		t.Errorf("other choices for a key in use: %d %s", status, body)
	}
	res, err := NewService(pool, "").GetApp(t.Context(), &authv1.GetAppRequest{Id: a.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.GetPreferences(); len(got) != 1 || len(got[0].GetChoices()) != 2 || got[0].GetDefaultValue() != "" {
		t.Errorf("preferences = %v", got)
	}
	if status, _ := send(a, secret, `{"preferences": []}`); status != 204 {
		t.Errorf("an app can't stop sharing: %d", status)
	}
}
