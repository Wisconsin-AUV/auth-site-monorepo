package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
)

func TestResponseHeaders(t *testing.T) {
	say := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	signIn, account := http.NewServeMux(), http.NewServeMux()
	for _, mux := range []*http.ServeMux{signIn, account} {
		mux.Handle("/", WebApp(say))
		mux.Handle("/rpc", say)
	}
	signIn.Handle("GET "+ContinuePath, say)
	h, err := Sites("https://auth.example.com", "https://id.example.com", signIn, account, say)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct{ name, method, url, policy string }{
		{"sign-in page", "GET", "https://auth.example.com/login", webPolicy},
		{"account page", "GET", "https://id.example.com/admin/emails", accountPolicy},
		{"API", "POST", "https://auth.example.com/rpc", plainPolicy},
		{"account API", "POST", "https://id.example.com/rpc", plainPolicy},
		{"sending someone back to an app", "GET", "https://auth.example.com" + ContinuePath + "?request=1", formPostPolicy},
		{"the same path on the account site", "GET", "https://id.example.com" + ContinuePath, accountPolicy},
		{"health", "GET", "https://auth.example.com/healthz", plainPolicy},
		{"another address", "GET", "https://evil.example/", plainPolicy},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tt.method, tt.url, nil))
		for header, want := range map[string]string{
			"Content-Security-Policy":   tt.policy,
			"X-Content-Type-Options":    "nosniff",
			"X-Frame-Options":           "DENY",
			"Referrer-Policy":           "strict-origin-when-cross-origin",
			"Strict-Transport-Security": "max-age=31536000",
		} {
			if got := w.Header().Get(header); got != want {
				t.Errorf("%s: %s = %q, want %q", tt.name, header, got, want)
			}
		}
		if !strings.Contains(tt.policy, "frame-ancestors 'none'") {
			t.Errorf("%s: can be framed: %s", tt.name, tt.policy)
		}
	}
}

func TestNoHSTSOverHTTP(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h, err := Sites("http://localhost:8080", "http://id.localhost:8080", ok, ok, ok)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost:8080/", nil))
	if got := w.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("Strict-Transport-Security = %q", got)
	}
}

// A library upgrade that changes the page would stop it posting to apps.
func TestFormPostPageFitsItsPolicy(t *testing.T) {
	w := httptest.NewRecorder()
	err := op.AuthResponseFormPostWithIssuer(w, "https://krill.example.com/callback",
		&op.CodeResponseType{Code: "code", State: "state"}, oidc.NewEncoder(), "https://auth.example.com")
	if err != nil {
		t.Fatal(err)
	}
	page := w.Body.String()
	handlers := regexp.MustCompile(`\son[a-z]+="([^"]*)"`).FindAllStringSubmatch(page, -1)
	if len(handlers) != 1 {
		t.Fatalf("want one event handler:\n%s", page)
	}
	sum := sha256.Sum256([]byte(html.UnescapeString(handlers[0][1])))
	hash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if !strings.Contains(formPostPolicy, "script-src 'unsafe-hashes' "+hash+";") {
		t.Errorf("the policy doesn't allow %q, whose hash is %s", handlers[0][1], hash)
	}
	for _, blocked := range []string{"<script", "<style", "<link", "<img", "style="} {
		if strings.Contains(page, blocked) {
			t.Errorf("the policy blocks %s:\n%s", blocked, page)
		}
	}
}

// The preview would lose anything else without saying so.
func TestEmailPreviewsFitTheAccountPolicy(t *testing.T) {
	previews, err := email.Previews(email.Sample{To: "wemby@wisc.edu", Name: "Wemby", Username: "wemby", Team: "Wisconsin AUV", PublicURL: "https://auth.example.com", Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range previews {
		rest := strings.ReplaceAll(p.Message.HTML, "<style></style>", "")
		for _, blocked := range []string{"<style", "<script", "<link", "<img", "url("} {
			if strings.Contains(rest, blocked) {
				t.Errorf("%s: the policy blocks %s", p.Name, blocked)
			}
		}
	}
}
