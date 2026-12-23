package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"index.html":           `<html>app ` + sessionSlot + `</script></html>`,
		"favicon.svg":          "icon",
		"assets/app-abc.js":    "js",
		"assets/app-abc.js.br": "small",
		"assets/app-abc.js.gz": "medium",
		"assets/font.woff2":    "font",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func noSession(http.ResponseWriter, *http.Request) ([]byte, string, bool) { return nil, "", true }

func get(t *testing.T, h http.Handler, path, acceptEncoding string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	r.Header.Set("Accept-Encoding", acceptEncoding)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHandler(t *testing.T) {
	h := Handler(testDir(t), noSession)
	for _, tt := range []struct {
		path   string
		status int
		body   string
		cache  string
	}{
		{"/", http.StatusOK, "app", "no-store"},
		{"/clips/12", http.StatusOK, "app", "no-store"},
		{"/index.html", http.StatusOK, "app", "no-store"},
		{"/favicon.svg", http.StatusOK, "icon", ""},
		{"/assets/app-abc.js", http.StatusOK, "js", "immutable"},
		{"/assets/app-old.js", http.StatusNotFound, "", ""},
		{"/../../etc/passwd", http.StatusOK, "app", "no-store"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			w := get(t, h, tt.path, "")
			if w.Code != tt.status {
				t.Fatalf("status = %d, want %d", w.Code, tt.status)
			}
			if !strings.Contains(w.Body.String(), tt.body) {
				t.Errorf("body = %q, want %q", w.Body, tt.body)
			}
			if got := w.Header().Get("Cache-Control"); !strings.Contains(got, tt.cache) || strings.Contains(got, "immutable") && w.Code != http.StatusOK {
				t.Errorf("Cache-Control = %q, want %q", got, tt.cache)
			}
		})
	}
}

func TestCompressed(t *testing.T) {
	h := Handler(testDir(t), noSession)
	for _, tt := range []struct{ path, accept, encoding, body string }{
		{"/assets/app-abc.js", "gzip, deflate, br, zstd", "br", "small"},
		{"/assets/app-abc.js", "gzip", "gzip", "medium"},
		{"/assets/app-abc.js", "br;q=0, gzip;q=0.5", "gzip", "medium"},
		{"/assets/app-abc.js", "", "", "js"},
		{"/assets/font.woff2", "br", "", "font"},
	} {
		w := get(t, h, tt.path, tt.accept)
		if got := w.Header().Get("Content-Encoding"); got != tt.encoding || w.Body.String() != tt.body {
			t.Errorf("%s for %q: %q as %q, want %q as %q", tt.path, tt.accept, w.Body, got, tt.body, tt.encoding)
		}
		if tt.encoding != "" && !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
			t.Errorf("Content-Type = %q", w.Header().Get("Content-Type"))
		}
		if w.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("%s has no Vary, so a cache could send it to a browser that can't read it", tt.path)
		}
	}
}

func TestSessionInPage(t *testing.T) {
	h := Handler(testDir(t), func(w http.ResponseWriter, r *http.Request) ([]byte, string, bool) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
			return nil, "", false
		}
		return []byte(`{"teamName":"Wisconsin AUV"}`), "", true
	})
	if got, want := get(t, h, "/", "").Body.String(), sessionSlot+`{"teamName":"Wisconsin AUV"}</script>`; !strings.Contains(got, want) {
		t.Errorf("page = %s, want it to have %s", got, want)
	}
	if w := get(t, h, "/away", ""); w.Code != http.StatusSeeOther || strings.Contains(w.Body.String(), "app") {
		t.Errorf("got %d %q, want only the redirect", w.Code, w.Body)
	}
	if w := get(t, h, "/assets/app-abc.js", ""); strings.Contains(w.Body.String(), "teamName") {
		t.Error("the session is in a file that is cached for everyone")
	}
}

func TestTheme(t *testing.T) {
	for theme, want := range map[string]string{
		"dark":       `<html data-theme="dark">`,
		"light":      `<html data-theme="light">`,
		"":           `<html>`,
		`"><script>`: `<html>`,
	} {
		h := Handler(testDir(t), func(http.ResponseWriter, *http.Request) ([]byte, string, bool) { return nil, theme, true })
		if got := get(t, h, "/", "").Body.String(); !strings.HasPrefix(got, want) {
			t.Errorf("%q: page = %s, want it to start with %s", theme, got, want)
		}
	}
}
