package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func testSites(t *testing.T) http.Handler {
	t.Helper()
	say := func(body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	}
	h, err := Sites("https://auth.example.com", "https://id.example.com", say("sign-in"), say("account"), say("healthy"))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSitesByHost(t *testing.T) {
	h := testSites(t)
	for _, tt := range []struct{ url, want string }{
		{"https://auth.example.com/", "sign-in"},
		{"https://AUTH.example.com:443/", "sign-in"},
		{"https://id.example.com/", "account"},
		{"https://id.example.com/healthz", "healthy"},
		{"http://10.0.0.5:8080/healthz", "healthy"},
		{"https://id.example.com:8443/", ""},
		{"https://evil.example/", ""},
		{"https://id.example.com.evil.example/", ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.url, nil))
		if tt.want == "" && w.Code != http.StatusMisdirectedRequest || tt.want != "" && w.Body.String() != tt.want {
			t.Errorf("%s: %d %q, want %q", tt.url, w.Code, w.Body, tt.want)
		}
	}
}

// Browsers send our cookies along with these, since every subdomain counts as
// the same site.
func TestOtherOriginsCantChangeAnything(t *testing.T) {
	h := testSites(t)
	for _, tt := range []struct {
		method, url, origin, fetchSite string
		ok                             bool
	}{
		{"POST", "https://id.example.com/rpc", "https://id.example.com", "same-origin", true},
		{"POST", "https://id.example.com/rpc", "https://wiki.example.com", "same-site", false},
		{"POST", "https://id.example.com/rpc", "https://auth.example.com", "same-site", false},
		{"POST", "https://auth.example.com/rpc", "https://id.example.com", "same-site", false},
		{"POST", "https://id.example.com/rpc", "https://evil.example", "cross-site", false},
		{"POST", "https://id.example.com/rpc", "https://wiki.example.com", "", false},
		{"GET", "https://auth.example.com/authorize", "", "cross-site", true},
		{"POST", "https://auth.example.com/authorize", "https://krill.example.com", "same-site", true},
		{"POST", "https://auth.example.com/oauth/token", "", "", true},
		{"PUT", "https://auth.example.com/api/app/roles", "", "", true},
		{"POST", "https://id.example.com/authorize", "https://krill.example.com", "same-site", false},
	} {
		r := httptest.NewRequestWithContext(t.Context(), tt.method, tt.url, nil)
		r.Header.Set("Sec-Fetch-Site", tt.fetchSite)
		r.Header.Set("Origin", tt.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if ok := w.Code == http.StatusOK; ok != tt.ok {
			t.Errorf("%s %s from %q (%s): %d, want ok %v", tt.method, tt.url, tt.origin, tt.fetchSite, w.Code, tt.ok)
		}
	}
}
