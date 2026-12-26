package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func testSlack() *Slack {
	return NewSlack(nil, func() SlackConfig {
		return SlackConfig{ClientID: "id", ClientSecret: "secret", TeamID: "T1", PublicURL: "https://auth.test", AccountURL: "https://id.test"}
	}, Cookies{Secure: true})
}

func TestSlackLogin(t *testing.T) {
	rec := httptest.NewRecorder()
	testSlack().Login(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/login", nil))

	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	if q.Get("team") != "T1" || q.Get("redirect_uri") != "https://auth.test/auth/slack/callback" {
		t.Errorf("redirect = %s", loc)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != q.Get("state") || !cookies[0].Secure ||
		cookies[0].Name != "__Host-"+stateCookie || cookies[0].Path != "/" {
		t.Errorf("state cookie = %+v, state = %q", cookies, q.Get("state"))
	}
}

func TestSlackReturnsOnlyToAppSignIns(t *testing.T) {
	const good = ContinuePath + "?request=1"
	for next, want := range map[string]string{
		good:                                  good,
		"/admin":                              "",
		"https://evil.example":                "",
		"//evil.example":                      "",
		ContinuePath + ".evil.example/?":      "",
		good + strings.Repeat("x", 300):       "",
		"/authorize/../auth/slack/login?next": "",
	} {
		rec := httptest.NewRecorder()
		testSlack().Login(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/login?next="+url.QueryEscape(next), nil))

		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/callback?error=access_denied", nil)
		for _, c := range rec.Result().Cookies() {
			req.AddCookie(c)
		}
		rec = httptest.NewRecorder()
		testSlack().Callback(rec, req)
		loc, err := url.Parse(rec.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if loc.Path != "/login" || loc.Query().Get("next") != want {
			t.Errorf("next %q: Location = %s", next, loc)
		}
	}
}

func TestSlackErrorShowsWhenSigningInAgain(t *testing.T) {
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/callback?error=access_denied", nil)
	req.Header.Set("Cookie", "__Host-auth_session=token; __Host-"+nextCookie+"="+url.QueryEscape(ContinuePath+"?request=1"))
	rec := httptest.NewRecorder()
	testSlack().Callback(rec, req)
	if loc := rec.Header().Get("Location"); !strings.HasSuffix(loc, "&again=1") {
		t.Errorf("Location = %s", loc)
	}
}

func TestSlackCallbackRejectsBadState(t *testing.T) {
	for _, cookie := range []string{"", "other"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/callback?code=good-code&state=abc", nil)
		if cookie != "" {
			req.Header.Set("Cookie", "__Host-"+stateCookie+"="+cookie)
		}
		rec := httptest.NewRecorder()
		testSlack().Callback(rec, req)
		if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/login?error=") {
			t.Errorf("cookie %q: Location = %q, want the login page", cookie, loc)
		}
	}
}

func TestSlackTurnedOffStopsSignIn(t *testing.T) {
	s := NewSlack(nil, func() SlackConfig { return SlackConfig{PublicURL: "https://auth.test"} }, Cookies{Secure: true})
	for _, path := range []string{"/auth/slack/login", "/auth/slack/callback?code=c&state=s"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("Cookie", "__Host-"+stateCookie+"=s")
		if strings.HasPrefix(path, "/auth/slack/login") {
			s.Login(rec, req)
		} else {
			s.Callback(rec, req)
		}
		if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/login?error=") {
			t.Errorf("%s redirected to %q", path, loc)
		}
	}
}

func TestOtherSitesCantStartSlackSignIn(t *testing.T) {
	s := NewSlack(nil, func() SlackConfig { return SlackConfig{ClientID: "1.2"} }, Cookies{})
	for from, want := range map[string]string{"cross-site": "/login", "same-origin": "https://slack.com/", "none": "https://slack.com/", "": "https://slack.com/"} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/login", nil)
		if from != "" {
			r.Header.Set("Sec-Fetch-Site", from)
		}
		w := httptest.NewRecorder()
		s.Login(w, r)
		if to := w.Header().Get("Location"); !strings.HasPrefix(to, want) {
			t.Errorf("%q: sent to %s", from, to)
		}
	}
}

func TestAfterSlack(t *testing.T) {
	const next, account = ContinuePath + "?request=1", "https://id.test/"
	for _, tt := range []struct {
		offered    bool
		next, want string
	}{
		{false, "", "/login"},
		{false, next, "/login?next=%2Fauthorize%2Fcontinue%3Frequest%3D1"},
		{true, "", account},
		{true, next, next},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/slack/callback", nil)
		if tt.offered {
			r.Header.Set("Cookie", PasskeyOfferedCookie+"=1")
		}
		if got := afterSlack(r, tt.next, account); got != tt.want {
			t.Errorf("offered=%v next=%q: %s, want %s", tt.offered, tt.next, got, tt.want)
		}
	}
}
