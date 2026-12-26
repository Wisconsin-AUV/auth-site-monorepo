package testaccount

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

type reply struct {
	status int
	body   string
	header http.Header
}

// get opens a path, as a browser would from fetchSite if there is one.
func (f fixture) get(path, fetchSite string) reply {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), http.MethodGet, f.url+path, nil)
	f.must(err)
	if fetchSite != "" {
		req.Header.Set("Sec-Fetch-Site", fetchSite)
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	f.must(err)
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	f.must(err)
	return reply{res.StatusCode, string(body), res.Header}
}

// open follows a sign-in link to the fixture's app.
func (f fixture) open(query string) reply {
	f.t.Helper()
	return f.get(signInPath+"?app="+url.QueryEscape(f.app.Name)+"&"+query, "")
}

func (f fixture) mustOpen(query string) db.User {
	f.t.Helper()
	r := f.open(query)
	if r.status != http.StatusFound {
		f.t.Fatalf("%s: %d %s", query, r.status, r.body)
	}
	return f.signedIn(r.header)
}

func TestSignInLink(t *testing.T) {
	f := newFixture(t)
	usual := f.mustOpen("role=labeler")
	f.wantAccess(usual, true, "labeler")
	if f.mustSignIn(as("labeler")).ID != usual.ID {
		t.Error("the link and the button sign in different people")
	}
	f.wantAccess(f.mustOpen("role=admin&role=labeler"), true, "labeler", "admin")
	f.wantAccess(f.mustOpen(""), true)
	f.wantAccess(f.mustOpen("access=none"), false)
	if f.mustOpen("role=labeler&new=true").ID == usual.ID {
		t.Error("new=true signed in the usual person")
	}
}

func TestSignInLinkAsSomeone(t *testing.T) {
	f := newFixture(t)
	ids := map[uuid.UUID]bool{}
	for _, p := range players[:10] {
		u := f.mustOpen("role=labeler&as=" + playerUsername(p))
		if u.Name != p || u.Username != playerUsername(p) {
			t.Errorf("signed in as %s (%s), want %s", u.Name, u.Username, p)
		}
		f.wantAccess(u, true, "labeler")
		ids[u.ID] = true
	}
	if len(ids) != 10 {
		t.Errorf("10 labelers are %d people", len(ids))
	}
	again := f.mustOpen("role=admin&as=" + playerUsername(players[3]))
	if !ids[again.ID] {
		t.Error("the same username became someone else")
	}
	f.wantAccess(again, true, "admin")
}

func TestSignInLinkGoesToTheApp(t *testing.T) {
	f := newFixture(t)
	for next, want := range map[string]string{
		"":                          "http://localhost:3002/",
		"/sign-in?a=b":              "http://localhost:3002/sign-in?a=b",
		"http://localhost:3002/x":   "http://localhost:3002/x",
		"http://localhost:3003/x":   "",
		"https://example.com":       "",
		"//example.com":             "",
		"javascript:alert(1)":       "",
		"http://a@example.com:3002": "",
	} {
		r := f.open("next=" + url.QueryEscape(next))
		if got := r.header.Get("Location"); got != want {
			t.Errorf("next=%s went to %q, want %q: %d %s", next, got, want, r.status, r.body)
		}
		if want == "" && (r.status != http.StatusBadRequest || r.header.Get("Set-Cookie") != "") {
			t.Errorf("next=%s: %d with the cookie %q", next, r.status, r.header.Get("Set-Cookie"))
		}
	}
}

func TestSignInLinkToThisSite(t *testing.T) {
	f := newFixture(t)
	r := f.get(signInPath+"?role=user&as="+playerUsername(players[0])+"&next=/account", "")
	if got := r.header.Get("Location"); got != "http://id.localhost:5173/sign-in?next=%2Faccount" {
		t.Fatalf("went to %q: %d %s", got, r.status, r.body)
	}
	u := f.signedIn(r.header)
	_, err := f.q.DeleteUser(t.Context(), u.ID)
	f.must(err)
}

func TestSignInLinkRefused(t *testing.T) {
	f := newFixture(t)
	for query, want := range map[string]int{
		"role=owner":                         http.StatusBadRequest,
		"roles=labeler":                      http.StatusBadRequest,
		"new=1":                              http.StatusBadRequest,
		"access=labeler":                     http.StatusBadRequest,
		"access=none&role=labeler":           http.StatusBadRequest,
		"role=labeler&new=true&as=ja-morant": http.StatusBadRequest,
		"role=labeler&as=nobody":             http.StatusNotFound,
	} {
		r := f.open(query)
		if r.status != want || r.header.Get("Set-Cookie") != "" || !strings.Contains(r.body, guidePath) {
			t.Errorf("%s: %d, want %d: %s", query, r.status, want, r.body)
		}
	}
	if r := f.get(signInPath+"?app=nothing", ""); r.status != http.StatusNotFound || !strings.Contains(r.body, f.app.Name) {
		t.Errorf("unknown app: %d %s", r.status, r.body)
	}
	if r := f.get(signInPath, ""); r.status != http.StatusBadRequest {
		t.Errorf("this site with no role: %d", r.status)
	}
	link := signInPath + "?role=labeler&app=" + f.app.Name
	if r := f.get(link, "cross-site"); r.status != http.StatusForbidden {
		t.Errorf("from another website: %d", r.status)
	}
	if r := f.get(link, "same-site"); r.status != http.StatusFound {
		t.Errorf("from an app on localhost: %d", r.status)
	}
}

func TestGuide(t *testing.T) {
	f := newFixture(t)
	u := f.mustOpen("role=labeler&role=admin")
	r := f.get(guidePath, "")
	for _, want := range []string{
		"http://localhost:5173" + signInPath + "?app=", "(app=" + f.app.Name + ")", "    developer\n",
		u.Username + ": labeler, admin\n", "josh-giddey",
	} {
		if r.status != http.StatusOK || !strings.Contains(r.body, want) {
			t.Errorf("the guide doesn't have %q: %d\n%s", want, r.status, r.body)
		}
	}
}
