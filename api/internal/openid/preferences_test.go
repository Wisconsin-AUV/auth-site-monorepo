package openid

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/oauth2"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
)

func (a testApp) sendPreferences(list string) {
	a.t.Helper()
	req, err := http.NewRequestWithContext(a.t.Context(), http.MethodPut, a.url+"/api/app/preferences", strings.NewReader(`{"preferences": [`+list+`]}`))
	if err != nil {
		a.t.Fatal(err)
	}
	req.SetBasicAuth(a.ClientID, a.ClientSecret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if body, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusNoContent {
		a.t.Fatalf("send preferences: %d %s", res.StatusCode, body)
	}
}

// preferences reads them, or changes them first if there's a body.
func (a testApp) preferences(tok *oauth2.Token, body string) (int, map[string]any) {
	a.t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPatch
	}
	req, err := http.NewRequestWithContext(a.t.Context(), method, a.url+"/api/preferences", strings.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	tok.SetAuthHeader(req)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out map[string]any
	if res.StatusCode != http.StatusUnauthorized {
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			a.t.Fatal(err)
		}
	}
	return res.StatusCode, out
}

func TestPreferencesFollowSomeoneBetweenApps(t *testing.T) {
	s := newServer(t)
	s.mux.HandleFunc("PUT /api/app/preferences", app.PreferencesHandler(s.pool))
	krill, sim := s.newApp(true), s.newApp(true)
	key := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")
	size, private := key+"_size", key+"_private"
	choice := func(def string, values ...string) string {
		list := make([]string, len(values))
		for i, v := range values {
			list[i] = `{"value": "` + v + `", "label": "` + v + `"}`
		}
		return `{"key": "` + size + `", "label": "Text size", "type": "choice", "default": "` + def + `", "choices": [` + strings.Join(list, ", ") + `]}`
	}
	krill.sendPreferences(choice("small", "small", "large", "huge") + `, {"key": "` + private + `", "label": "Row height", "type": "number"}`)
	sim.sendPreferences(choice("large", "small", "large"))
	inKrill, inSim := krill.tokens(), sim.tokens()
	want := func(when string, a testApp, tok *oauth2.Token, key string, value any) {
		t.Helper()
		if status, got := a.preferences(tok, ""); status != http.StatusOK || got[key] != value {
			t.Errorf("%s: %s = %v, want %v", when, key, got[key], value)
		}
	}
	change := func(a testApp, tok *oauth2.Token, body string, status int) {
		t.Helper()
		if got, answer := a.preferences(tok, body); got != status {
			t.Errorf("%s: status = %d, want %d: %v", body, got, status, answer)
		}
	}

	want("not picked", krill, inKrill, "theme", "auto")
	want("not picked", krill, inKrill, size, "small")
	want("not picked", sim, inSim, size, "large")
	want("no default", krill, inKrill, private, nil)

	change(krill, inKrill, `{"theme": "dark", "`+size+`": "small", "`+private+`": 32}`, http.StatusOK)
	want("picked in the other app", sim, inSim, "theme", "dark")
	want("picked in the other app", sim, inSim, size, "small")
	if _, got := sim.preferences(inSim, ""); len(got) != 2 {
		t.Errorf("an app got a preference it didn't send: %v", got)
	}

	change(krill, inKrill, `{"`+size+`": "huge"}`, http.StatusOK)
	want("picked something this app doesn't have", sim, inSim, size, "large")

	change(sim, inSim, `{"`+private+`": 1}`, http.StatusBadRequest)
	want("changed by an app that didn't send it", krill, inKrill, private, 32.0)
	change(sim, inSim, `{"theme": "light", "`+size+`": "huge"}`, http.StatusBadRequest)
	want("one of the changes was bad", krill, inKrill, "theme", "dark")
	change(sim, inSim, `"dark"`, http.StatusBadRequest)

	change(sim, inSim, `{"theme": null}`, http.StatusOK)
	want("cleared", krill, inKrill, "theme", "auto")

	info, err := krill.userInfo(inKrill)
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Preferences map[string]any `json:"preferences"`
	}
	if err := info.Claims(&claims); err != nil {
		t.Fatal(err)
	}
	if got := claims.Preferences; len(got) != 3 || got["theme"] != "auto" || got[size] != "huge" {
		t.Errorf("preferences in userinfo = %v", got)
	}

	if status, _ := krill.preferences(&oauth2.Token{AccessToken: "guess"}, `{"theme": "dark"}`); status != http.StatusUnauthorized {
		t.Errorf("a made-up token: status = %d", status)
	}
	s.exec(`DELETE FROM sessions WHERE user_id = $1`, s.user.ID)
	if status, _ := krill.preferences(inKrill, `{"theme": "dark"}`); status != http.StatusUnauthorized {
		t.Errorf("after signing out: status = %d", status)
	}
}
