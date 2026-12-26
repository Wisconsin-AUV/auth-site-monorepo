package testaccount

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

const (
	guidePath  = "/test-accounts"
	signInPath = "/test-accounts/sign-in"
)

// Register adds plain links that do what the sign-in page's buttons do, for
// scripts and coding agents.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+guidePath, s.guide)
	mux.HandleFunc("GET "+signInPath, s.signInLink)
}

const guideText = `Test accounts sign you in with any role, without a password. They only work on
localhost.

Open a link like this in a browser, or with curl -L and a cookie jar:

  %[1]s?app=Krill&role=labeler&next=/sign-in

  app     one of the apps below. Leave it out for this site.
  role    one of the app's roles. Repeat it for several, or leave it out for none.
  access  "none" for someone who can't open the app
  as      a username. The same one is always the same person, so use it when you
          need several people. The players at the end work without being made first.
  new     "true" for a random player who the app hasn't seen before
  next    the page of the app to go to. Its own sign-in page is best, because the
          app may still have someone else signed in.

Without as or new, you're always the same person for the same roles.
`

// guide explains the links and lists what can go in them.
func (s *Service) guide(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	fmt.Fprintf(&b, guideText, s.opts.SignInURL+signInPath)
	err := rpc.InTx(r.Context(), s.pool, func(q *db.Queries) error {
		apps, err := q.ListApps(r.Context())
		if err != nil {
			return rpc.Internal(err, "list apps")
		}
		for _, row := range apps {
			if err := describeApp(r.Context(), q, &b, row.App); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	b.WriteString("\nPlayers\n")
	for row := range slices.Chunk(players, 5) {
		usernames := make([]string, len(row))
		for i, p := range row {
			usernames[i] = playerUsername(p)
		}
		fmt.Fprintf(&b, "  %s\n", strings.Join(usernames, " "))
	}
	writeText(w, http.StatusOK, b.String())
}

func describeApp(ctx context.Context, q *db.Queries, b *strings.Builder, a db.App) error {
	if a.Internal {
		fmt.Fprintf(b, "\n%s (this site, so leave out app)\n", a.Name)
	} else {
		fmt.Fprintf(b, "\n%s (app=%s)\n", a.Name, url.QueryEscape(a.Name))
	}
	roles, err := currentRoles(ctx, q, a)
	if err != nil {
		return err
	}
	b.WriteString("  Roles\n")
	for _, role := range roles {
		fmt.Fprintf(b, "    %s\n", strings.TrimSuffix(role.Key+": "+strings.Join(role.Permissions, ", "), ": "))
	}
	if len(roles) == 0 {
		b.WriteString("    None yet. An app that has its own sends them when it starts.\n")
	}
	people, err := q.ListAppAccess(ctx, a.ID)
	if err != nil {
		return rpc.Internal(err, "list people")
	}
	heading := "  Test accounts so far\n"
	for _, p := range people {
		// Everyone is listed, but only those signed in to this app have their
		// own setting in it.
		if !isTest(db.User{ID: p.AppAccess.UserID}) || p.AppAccess.Source != "own" {
			continue
		}
		own := access.Own{Allowed: p.AppAccess.Allowed, Roles: p.AppAccess.Roles}
		fmt.Fprintf(b, "%s    %s: %s\n", heading, p.Username, describe(own))
		heading = ""
	}
	return nil
}

func describe(own access.Own) string {
	switch {
	case !own.Allowed:
		return "no access"
	case len(own.Roles) == 0:
		return "no role"
	}
	return strings.Join(own.Roles, ", ")
}

func currentRoles(ctx context.Context, q *db.Queries, a db.App) ([]db.AppRole, error) {
	roles, err := q.ListAppRoles(ctx, pgtype.UUID{Bytes: a.ID, Valid: true})
	if err != nil {
		return nil, rpc.Internal(err, "list roles")
	}
	return slices.DeleteFunc(roles, func(r db.AppRole) bool { return r.RemovedAt.Valid }), nil
}

// signInLink signs in and goes to the app.
func (s *Service) signInLink(w http.ResponseWriter, r *http.Request) {
	// A link changes who is signed in, so other websites can't send people here.
	// Apps on other ports of localhost count as the same site.
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(w, connect.NewError(connect.CodePermissionDenied, errors.New("this link can't be opened from another website")))
		return
	}
	query := r.URL.Query()
	for key := range query {
		if !slices.Contains([]string{"app", "role", "access", "as", "new", "next"}, key) {
			writeError(w, rpc.Invalid("there's no %q setting", key))
			return
		}
	}
	who := person{username: query.Get("as"), fresh: query.Get("new") == "true"}
	noAccess := query.Get("access") == "none"
	switch {
	case query.Has("new") && !who.fresh:
		writeError(w, rpc.Invalid("new can only be true"))
		return
	case query.Has("access") && !noAccess:
		writeError(w, rpc.Invalid("access can only be none. Use role for anything else"))
		return
	case who.username != "" && who.fresh:
		writeError(w, rpc.Invalid("use either as or new, not both"))
		return
	case noAccess && query.Has("role"):
		writeError(w, rpc.Invalid("someone with no access can't have a role"))
		return
	}
	own := ownAccess(!noAccess, query["role"])

	ctx, err := s.opts.Cookies.RequestContext(r, db.New(s.pool), "")
	if err != nil {
		writeError(w, err)
		return
	}
	var message, to string
	var cookie *http.Cookie
	err = rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		a, err := findApp(ctx, q, query.Get("app"))
		if err != nil {
			return err
		}
		if a.Internal && len(own.Roles) == 0 {
			return rpc.Invalid("everyone has a role on this site, so add role=user or role=admin. To sign in to an app, add app")
		}
		if to, err = s.destination(ctx, q, a, query.Get("next")); err != nil {
			return err
		}
		var u db.User
		if u, cookie, err = s.signIn(ctx, q, a, own, who); err != nil {
			return err
		}
		message = fmt.Sprintf("Signed in as %s (%s) with %s in %s. Continue at %s\n", u.Name, u.Username, describe(own), a.Name, to)
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	http.SetCookie(w, cookie)
	w.Header().Set("Location", to)
	writeText(w, http.StatusFound, message)
}

// findApp returns the app with a name or client ID, locked, or this site itself
// for "".
func findApp(ctx context.Context, q *db.Queries, name string) (db.App, error) {
	if name == "" {
		return signingInTo(ctx, q, "")
	}
	apps, err := q.ListApps(ctx)
	if err != nil {
		return db.App{}, rpc.Internal(err, "list apps")
	}
	var found []db.App
	var ids, others []string
	for _, row := range apps {
		if row.App.ID.String() == name || strings.EqualFold(row.App.Name, name) {
			found = append(found, row.App)
			ids = append(ids, row.App.ID.String())
		} else if !row.App.Internal {
			others = append(others, row.App.Name)
		}
	}
	switch {
	case len(found) == 0:
		return db.App{}, connect.NewError(connect.CodeNotFound,
			fmt.Errorf("there's no app called %q. The apps are: %s", name, strings.Join(others, ", ")))
	case len(found) > 1:
		return db.App{}, rpc.Invalid("several apps are called %q, so use a client ID instead: %s", name, strings.Join(ids, ", "))
	}
	a, err := q.LockApp(ctx, found[0].ID)
	if err != nil {
		return db.App{}, rpc.DBError(err, "app")
	}
	return a, nil
}

// destination resolves next against the app's address, and refuses to leave it.
func (s *Service) destination(ctx context.Context, q *db.Queries, a db.App, next string) (string, error) {
	if a.Internal {
		// This starts a session on the account site, which only goes to its own
		// pages.
		return s.opts.AccountURL + "/sign-in?" + url.Values{"next": {next}}.Encode(), nil
	}
	row, err := q.GetApp(ctx, a.ID)
	if err != nil {
		return "", rpc.DBError(err, "app")
	}
	var bases []*url.URL
	for _, address := range append([]string{a.Url}, row.SignInUris...) {
		if u, err := url.Parse(address); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			bases = append(bases, u)
		}
	}
	if len(bases) == 0 {
		return "", connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("%s has no web address to go to", a.Name))
	}
	if next == "" {
		if a.Url != "" {
			return a.Url, nil
		}
		next = "/"
	}
	to, err := bases[0].Parse(next)
	if err != nil || !slices.ContainsFunc(bases, func(b *url.URL) bool { return b.Scheme == to.Scheme && b.Host == to.Host }) {
		return "", rpc.Invalid("next has to be a page of %s, like /sign-in", a.Name)
	}
	return to.String(), nil
}

func writeText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(text))
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	message := "something went wrong; the server's log says what"
	switch connect.CodeOf(err) { //nolint:exhaustive // the rest aren't the caller's doing
	case connect.CodeInvalidArgument, connect.CodeFailedPrecondition:
		status = http.StatusBadRequest
	case connect.CodeAlreadyExists:
		status = http.StatusConflict
	case connect.CodePermissionDenied:
		status = http.StatusForbidden
	case connect.CodeNotFound:
		status = http.StatusNotFound
	}
	var known *connect.Error
	if status == http.StatusInternalServerError {
		slog.Error("test account link", "err", err)
	} else if errors.As(err, &known) {
		message = known.Message()
	}
	writeText(w, status, message+". See "+guidePath+" for what works.\n")
}
