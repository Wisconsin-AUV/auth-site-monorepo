package auth

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"

	"google.golang.org/protobuf/encoding/protojson"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
)

// PageSession returns what GetSession tells the browser asking for a page, and
// its theme, to
// send along with it. Pages that would only send the browser elsewhere are
// answered with a redirect and return false, so that it doesn't load the web
// app just for that. The web app does the same when it gets no session.
func (s *Service) PageSession(w http.ResponseWriter, r *http.Request) (data []byte, theme string, ok bool) {
	opts := s.opts()
	ctx, err := opts.Cookies.RequestContext(r, s.q, opts.ClientIPHeader)
	if err != nil {
		slog.WarnContext(ctx, "load the session for a page", "err", err)
		return nil, "", true
	}
	session, err := s.GetSession(ctx, &authv1.GetSessionRequest{})
	if err != nil {
		slog.WarnContext(ctx, "load the session for a page", "err", err)
		return nil, "", true
	}
	// Not for icons and the like, which would each start a sign-in.
	if r.Header.Get("Sec-Fetch-Dest") == "document" {
		if to := elsewhere(siteFrom(ctx), r.URL, session); to != "" {
			http.Redirect(w, r, to, http.StatusSeeOther)
			return nil, "", false
		}
	}
	raw, err := protojson.Marshal(session)
	if err != nil {
		slog.WarnContext(ctx, "encode the session for a page", "err", err)
		return nil, "", true
	}
	// Names can have a </script> in them.
	var safe bytes.Buffer
	json.HTMLEscape(&safe, raw)
	return safe.Bytes(), session.GetTheme(), true
}

// elsewhere is where the browser has to go before it can see a page, or empty.
func elsewhere(site Site, page *url.URL, session *authv1.GetSessionResponse) string {
	if site == SignInSite {
		if page.Path == "/" {
			return session.GetIdUrl() + "/"
		}
		return ""
	}
	user := session.GetUser()
	if page.Path == "/error" || (user != nil && (user.GetEmailVerified() || !session.GetEmailVerificationRequired())) {
		return ""
	}
	if page.Path == "/" {
		return "/sign-in"
	}
	return "/sign-in?" + url.Values{"next": {page.RequestURI()}}.Encode()
}
