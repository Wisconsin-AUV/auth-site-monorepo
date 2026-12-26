package auth

import "net/http"

const (
	// plainPolicy is for anything that isn't a page of the web app.
	plainPolicy = "default-src 'none'; frame-ancestors 'none'"

	webPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
		"font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

	// Email previews are shown in an iframe, which inherits the page's policy.
	// Emails are styled with style attributes, and have an empty style element,
	// allowed here by the hash of nothing.
	accountPolicy = webPolicy + "; style-src-elem 'self' 'sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU='; " +
		"style-src-attr 'unsafe-inline'"

	// The OpenID library answers response_mode=form_post with a page that posts
	// itself to the app from an onload attribute, allowed here by its hash.
	// form-action is left out so the post can reach the app.
	formPostPolicy = "default-src 'none'; " +
		"script-src 'unsafe-hashes' 'sha256-FRuPMoCm2v334i+3oP3jLBT4RnmwV1pycDQaxVXK4MY='; " +
		"base-uri 'none'; frame-ancestors 'none'"
)

// secureHeaders limits what a browser does with any response. WebApp loosens
// the policy for pages that have things to load.
func secureHeaders(https bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		policy := plainPolicy
		if r.URL.Path == ContinuePath {
			policy = formPostPolicy
		}
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// Not stricter, since apps check the Origin of forms we post to them.
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// WebApp serves the web app's pages with the policy they need.
func WebApp(pages http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		policy := webPolicy
		if siteFrom(r.Context()) == AccountSite {
			policy = accountPolicy
		}
		w.Header().Set("Content-Security-Policy", policy)
		pages.ServeHTTP(w, r)
	})
}
