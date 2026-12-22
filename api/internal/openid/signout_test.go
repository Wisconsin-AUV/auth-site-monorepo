package openid

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/group"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/user"
)

// listener is an app that is told about sign-outs. fail has it answer with an
// error that many times first.
type listener struct {
	testApp
	mu    sync.Mutex
	fail  int
	heard map[string]string
}

func (s *server) newListener() *listener {
	s.t.Helper()
	l := &listener{heard: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.fail > 0 {
			l.fail--
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		token, err := l.provider.Verifier(&oidc.Config{ClientID: l.ClientID}).VerifyLogout(r.Context(), r.PostFormValue("logout_token"))
		if err != nil {
			s.t.Errorf("logout token: %v", err)
			return
		}
		l.heard[token.SessionID] = token.Subject
	}))
	s.t.Cleanup(srv.Close)
	l.testApp = s.connect(app.Settings{Name: "Krill", SignInURIs: []string{callback}, RequirePKCE: true, BackchannelLogoutURI: srv.URL})
	return l
}

// sessionIn returns a new session of u's that has signed in to every one of apps.
func (s *server) sessionIn(u db.User, apps ...testApp) (sid string, b browser) {
	s.t.Helper()
	b = s.newBrowser()
	b.signIn(u)
	for _, a := range apps {
		tok, err := a.exchange(a.code(b))
		if err != nil {
			s.t.Fatal(err)
		}
		id, _ := a.idToken(tok)
		var claims struct {
			SessionID string `json:"sid"`
		}
		if err := id.Claims(&claims); err != nil {
			s.t.Fatal(err)
		}
		sid = claims.SessionID
	}
	return sid, b
}

// deliver runs the relay and its jobs the way the server does.
func (s *server) deliver() {
	s.t.Helper()
	migrator, err := rivermigrate.New(riverpgxv5.New(s.pool), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := migrator.Migrate(s.t.Context(), rivermigrate.DirectionUp, nil); err != nil {
		s.t.Fatal(err)
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, NewSignOutWorker(s.p))
	jobs, err := river.NewClient(riverpgxv5.New(s.pool), &river.Config{
		Queues: map[string]river.QueueConfig{SignOutQueue: {MaxWorkers: SignOutWorkers}}, Workers: workers, TestOnly: true,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	if err := jobs.Start(ctx); err != nil {
		s.t.Fatal(err)
	}
	relayed := make(chan struct{})
	go func() {
		s.p.RelaySignOuts(ctx, jobs)
		close(relayed)
	}()
	s.t.Cleanup(func() {
		stop()
		<-relayed
		<-jobs.Stopped()
	})
}

func (l *listener) wait(sids map[string]string) {
	l.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		missing := ""
		l.mu.Lock()
		for name, sid := range sids {
			if _, ok := l.heard[sid]; !ok {
				missing = name
			}
		}
		l.mu.Unlock()
		if missing == "" {
			return
		}
		if time.Now().After(deadline) {
			l.t.Fatalf("the app wasn't told after: %s", missing)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAppsHearOfEverySignOut(t *testing.T) {
	s := newServerIn(t, newSchema(t))
	l, other, quiet := s.newListener(), s.newListener(), s.newApp(true)
	admin := s.newUser()
	if _, err := access.SetSiteRole(t.Context(), s.q, admin, access.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithUser(t.Context(), admin)
	users, sessions := user.NewService(s.pool, nil), user.NewSessionService(s.pool)
	rights, groups, apps := access.NewService(s.pool), group.NewService(s.pool), app.NewService(s.pool, s.url)
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	inGroup := func(u db.User) string {
		t.Helper()
		g, err := groups.CreateGroup(ctx, &authv1.CreateGroupRequest{Name: "Leads " + u.Username})
		must(g, err)
		id := g.GetGroup().GetId()
		must(groups.AddGroupMembers(ctx, &authv1.AddGroupMembersRequest{GroupId: id, UserIds: []string{u.ID.String()}}))
		must(rights.SetGroupAccess(ctx, &authv1.SetGroupAccessRequest{AppId: l.ClientID, GroupId: id, Allowed: true}))
		return id
	}

	// Every way below ends the whole session, so both apps are told. The rest only
	// take away one app.
	both, one := map[string]string{}, map[string]string{}
	stays, _ := s.sessionIn(admin, l.testApp, other.testApp)
	for name, end := range map[string]func(u db.User, sid string, b browser){
		"signing out from an app": func(u db.User, _ string, b browser) {
			tok, err := l.exchange(l.code(b))
			must(tok, err)
			_, raw := l.idToken(tok)
			b.get(s.url + "/end_session?" + url.Values{"id_token_hint": {raw}}.Encode())
		},
		"deactivating": func(u db.User, _ string, _ browser) {
			must(users.DeactivateUser(ctx, &authv1.DeactivateUserRequest{Id: u.ID.String()}))
		},
		"deleting the account": func(u db.User, _ string, _ browser) {
			must(users.DeleteUser(ctx, &authv1.DeleteUserRequest{Id: u.ID.String()}))
		},
		"signing out everywhere": func(u db.User, _ string, _ browser) {
			must(nil, s.q.DeleteUserSessions(ctx, u.ID))
		},
		"revoking the session": func(_ db.User, sid string, _ browser) {
			must(sessions.RevokeSession(ctx, &authv1.RevokeSessionRequest{Id: sid}))
		},
		"someone else signing in": func(_ db.User, _ string, b browser) { b.signIn(s.newUser()) },
		"the session running out": func(u db.User, _ string, _ browser) {
			s.exec(`UPDATE sessions SET expires_at = now() WHERE user_id = $1`, u.ID)
			must(nil, NewUpkeepWorker(s.p).Work(ctx, nil))
		},
	} {
		u := s.newUser()
		sid, b := s.sessionIn(u, l.testApp, other.testApp, quiet)
		end(u, sid, b)
		both[name], one[name] = sid, sid
	}

	setOwn := func(u db.User, allowed bool) {
		t.Helper()
		must(rights.SetUserAccess(ctx, &authv1.SetUserAccessRequest{
			AppId: l.ClientID, UserId: u.ID.String(), Own: &authv1.OwnAccess{Allowed: allowed},
		}))
	}
	barred, member, removed, disbanded := s.newUser(), s.newUser(), s.newUser(), s.newUser()
	one["losing access"], _ = s.sessionIn(barred, l.testApp, other.testApp)
	setOwn(barred, false)
	// Groups only matter once the app isn't open to everyone.
	inGroup(member)
	from, whole := inGroup(removed), inGroup(disbanded)
	keeps, _ := s.sessionIn(member, l.testApp)
	one["leaving the group"], _ = s.sessionIn(removed, l.testApp)
	one["the group being deleted"], _ = s.sessionIn(disbanded, l.testApp)
	one["closing the app"], _ = s.sessionIn(s.newUser(), l.testApp)
	setOwn(admin, true)
	must(apps.SetAppOpen(ctx, &authv1.SetAppOpenRequest{Id: l.ClientID}))
	must(groups.RemoveGroupMember(ctx, &authv1.RemoveGroupMemberRequest{GroupId: from, UserId: removed.ID.String()}))
	must(groups.DeleteGroup(ctx, &authv1.DeleteGroupRequest{Id: whole}))

	l.mu.Lock()
	l.fail = 1
	l.mu.Unlock()
	s.deliver()
	l.wait(one)
	other.wait(both)

	l.mu.Lock()
	defer l.mu.Unlock()
	other.mu.Lock()
	defer other.mu.Unlock()
	if len(l.heard) != len(one) || len(other.heard) != len(both) {
		t.Errorf("told of %d and %d sign-outs, want %d and %d", len(l.heard), len(other.heard), len(one), len(both))
	}
	for _, sid := range []string{stays, keeps} {
		if l.heard[sid] != "" {
			t.Error("told that someone still signed in was signed out")
		}
	}
	if sub := l.heard[one["deactivating"]]; uuid.Validate(sub) != nil {
		t.Errorf("sub = %q", sub)
	}
}

func TestHangingAppDoesntHoldUpOthers(t *testing.T) {
	s := newServerIn(t, newSchema(t))
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hang }))
	defer srv.Close()
	defer close(hang)
	hanging := s.connect(app.Settings{Name: "Stuck", SignInURIs: []string{callback}, BackchannelLogoutURI: srv.URL})
	l := s.newListener()
	sid, _ := s.sessionIn(s.user, l.testApp)
	for range 3 * SignOutWorkers {
		s.exec(`INSERT INTO sign_outs (app_id, user_id, session_id) VALUES ($1, $2, $3)`, hanging.ClientID, s.user.ID, uuid.New())
	}
	if err := s.q.DeleteUserSessions(t.Context(), s.user.ID); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s.deliver()
	l.wait(map[string]string{"signing out": sid})
	if took := time.Since(start); took > appTimeout {
		t.Errorf("told after %s", took)
	}
}

func TestSignOutMessageStaysWithTheApp(t *testing.T) {
	s := newServer(t)
	leaked := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer elsewhere.Close()
	moved := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusTemporaryRedirect))
	defer moved.Close()
	a := s.connect(app.Settings{Name: "Krill", SignInURIs: []string{callback}, BackchannelLogoutURI: moved.URL})
	id := uuid.MustParse(a.ClientID)
	job := func(id uuid.UUID) *river.Job[SignOutArgs] {
		return &river.Job[SignOutArgs]{Args: SignOutArgs{AppID: id, UserID: s.user.ID, SessionID: uuid.New()}}
	}
	w := NewSignOutWorker(s.p)
	if err := w.Work(t.Context(), job(id)); err == nil || leaked {
		t.Errorf("err = %v, followed the redirect: %v", err, leaked)
	}
	// Nobody is left to tell, so it isn't tried again.
	if err := s.q.DeleteApp(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if err := w.Work(t.Context(), job(id)); err != nil {
		t.Error(err)
	}
}

// Someone can finish signing in just as their session is being ended.
func TestSignInDuringASignOutIsHeardOf(t *testing.T) {
	s := newServerIn(t, newSchema(t))
	l := s.newListener()
	b := s.newBrowser()
	b.signIn(s.user)
	rows, err := s.q.ListSessions(t.Context(), db.ListSessionsParams{UserID: pgtype.UUID{Bytes: s.user.ID, Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := db.New(tx).CreateAppSession(t.Context(), db.CreateAppSessionParams{
		AppID: uuid.MustParse(l.ClientID), Scopes: []string{}, SessionID: rows[0].ID, SignedInAt: rows[0].CreatedAt,
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- s.q.DeleteUserSessions(context.Background(), s.user.ID) }()
	select {
	case err := <-done:
		t.Fatalf("the sign-out didn't wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if out, err := s.q.TakeSignOuts(t.Context()); err != nil || len(out) != 1 || out[0].SessionID != rows[0].ID {
		t.Errorf("sign-outs = %v, %v", out, err)
	}
}

func TestLosingARoleSignsOutOfTheApp(t *testing.T) {
	s := newServerIn(t, newSchema(t))
	l := s.newListener()
	admin := s.newUser()
	if _, err := access.SetSiteRole(t.Context(), s.q, admin, access.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	ctx, rights := auth.WithUser(t.Context(), admin), access.NewService(s.pool)
	set := func(u db.User, roles ...string) {
		t.Helper()
		if _, err := rights.SetUserAccess(ctx, &authv1.SetUserAccessRequest{
			AppId: l.ClientID, UserId: u.ID.String(), Own: &authv1.OwnAccess{Allowed: true, RoleKeys: roles},
		}); err != nil {
			t.Fatal(err)
		}
	}
	l.setAccess(admin, true, "viewer", "editor")
	demoted, raised, promoted := s.newUser(), s.newUser(), s.newUser()
	set(demoted, "viewer", "editor")
	set(raised, "viewer")
	set(promoted, "viewer")
	told := map[string]string{}
	told["losing a role"], _ = s.sessionIn(demoted, l.testApp)
	told["losing a role gained since"], _ = s.sessionIn(raised, l.testApp)
	stays, _ := s.sessionIn(promoted, l.testApp)
	set(demoted, "viewer")
	set(raised, "viewer", "editor")
	set(raised, "viewer")
	set(promoted, "viewer", "editor")

	s.deliver()
	l.wait(told)
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.heard[stays]; ok || len(l.heard) != len(told) {
		t.Errorf("told of %d sign-outs, want %d, and of the one who gained a role: %v", len(l.heard), len(told), ok)
	}
}
