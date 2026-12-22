package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Site is one of the two addresses this server answers on. They are kept apart
// so that a hole in the pages people use every day can't reach the session
// that signs them in to every app.
type Site int

const (
	// SignInSite signs people in, here and to other apps.
	SignInSite Site = iota
	// AccountSite has everyone's account and the admin panel.
	AccountSite
)

type siteKey struct{}

// WithSite marks a request as made to site.
func WithSite(ctx context.Context, site Site) context.Context {
	return context.WithValue(ctx, siteKey{}, site)
}

func siteFrom(ctx context.Context) Site {
	s, _ := ctx.Value(siteKey{}).(Site)
	return s
}

// Sites serves each site at its address. Other addresses only get health,
// since answering them would let any name pointed at this server act as one.
func Sites(signInURL, accountURL string, signIn, account, health http.Handler) (http.Handler, error) {
	hosts := map[string]http.Handler{}
	for _, s := range []struct {
		site    Site
		address string
		handler http.Handler
	}{{SignInSite, signInURL, signIn}, {AccountSite, accountURL, account}} {
		u, err := url.Parse(s.address)
		if err != nil {
			return nil, fmt.Errorf("read address: %w", err)
		}
		hosts[bareHost(u.Host, u.Scheme)] = protect(s.site, s.handler)
	}
	scheme, _, _ := strings.Cut(signInURL, ":")
	return secureHeaders(scheme == "https", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			health.ServeHTTP(w, r)
			return
		}
		h, ok := hosts[bareHost(r.Host, scheme)]
		if !ok {
			http.Error(w, "nothing is served at this address", http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, r)
	})), nil
}

// protect refuses anything that could change something when another site's page
// sent it. Cookies can't tell our sites from the team's other subdomains.
func protect(site Site, next http.Handler) http.Handler {
	p := http.NewCrossOriginProtection()
	if site == SignInSite {
		// Apps call these from anywhere, and none of them trusts a cookie on a
		// POST.
		for _, path := range []string{"/authorize", "/end_session", "/userinfo", "/oauth/token", "/revoke"} {
			p.AddInsecureBypassPattern("POST " + path)
		}
	}
	return p.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithSite(r.Context(), site)))
	}))
}

// bareHost drops the port a browser leaves out.
func bareHost(host, scheme string) string {
	port := ":80"
	if scheme == "https" {
		port = ":443"
	}
	return strings.ToLower(strings.TrimSuffix(host, port))
}
