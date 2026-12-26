package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

func TestElsewhere(t *testing.T) {
	verified := &authv1.User{EmailVerified: true}
	unverified := &authv1.User{}
	for _, tt := range []struct {
		name string
		site Site
		page string
		user *authv1.User
		want string
	}{
		{"signed out", AccountSite, "/", nil, "/sign-in"},
		{"signed out on a page", AccountSite, "/admin/invites?tab=emails", nil, "/sign-in?next=%2Fadmin%2Finvites%3Ftab%3Demails"},
		{"signed in", AccountSite, "/account", verified, ""},
		{"unverified email", AccountSite, "/account", unverified, "/sign-in?next=%2Faccount"},
		// It would come right back if signing in is what failed.
		{"error page", AccountSite, "/error?reason=sign-in", nil, ""},
		{"sign-in page", SignInSite, "/login", nil, ""},
		{"front of the sign-in site", SignInSite, "/", nil, "https://id.example.com/"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			page := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.page, nil).URL
			got := elsewhere(tt.site, page, &authv1.GetSessionResponse{
				User: tt.user, EmailVerificationRequired: true, IdUrl: "https://id.example.com",
			})
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPageSession(t *testing.T) {
	s, _ := testService(t)
	ctx := WithSite(t.Context(), SignInSite)
	u := testUser(t, s, true)
	// People choose their own name, and this one tries to end the script element.
	const name = `</script><script>alert(1)</script>`
	if _, err := s.pool.Exec(ctx, "UPDATE users SET name = $1 WHERE id = $2", name, u.ID); err != nil {
		t.Fatal(err)
	}
	cookie, err := s.opts().Cookies.StartSession(ctx, s.q, u.ID, MethodPassword)
	if err != nil {
		t.Fatal(err)
	}

	load := func(c *http.Cookie) (string, *authv1.GetSessionResponse) {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "/login", nil)
		if c != nil {
			r.AddCookie(c)
		}
		data, _, ok := s.PageSession(httptest.NewRecorder(), r)
		if !ok {
			t.Fatal("the page was answered with something else")
		}
		var res authv1.GetSessionResponse
		if err := protojson.Unmarshal(data, &res); err != nil {
			t.Fatal(err)
		}
		return string(data), &res
	}

	data, res := load(cookie)
	if res.GetTheme() != "" {
		t.Errorf("theme = %q for someone who hasn't picked", res.GetTheme())
	}
	for picked, want := range map[string]string{"dark": "dark", "auto": ""} {
		if err := s.q.SetUserPreference(ctx, db.SetUserPreferenceParams{UserID: u.ID, Key: "theme", Value: []byte(`"` + picked + `"`)}); err != nil {
			t.Fatal(err)
		}
		if _, res := load(cookie); res.GetTheme() != want {
			t.Errorf("theme = %q after picking %s", res.GetTheme(), picked)
		}
	}
	if strings.Contains(data, "<") {
		t.Errorf("the name can end the script element: %s", data)
	}
	if res.GetUser().GetName() != name {
		t.Errorf("name = %q, want %q", res.GetUser().GetName(), name)
	}
	if _, res := load(nil); res.GetUser() != nil {
		t.Error("a browser without the cookie got the account")
	}
	cookie.Value = "guess"
	if _, res := load(cookie); res.GetUser() != nil {
		t.Error("a made-up cookie got the account")
	}
}
