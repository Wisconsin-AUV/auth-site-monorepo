package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	providerSlack = "slack"

	stateCookie = "auth_slack_state"
	// inviteCookie carries an invite token through Slack's redirect without
	// sending it to Slack.
	inviteCookie = "auth_slack_invite"
	// nextCookie carries the app sign-in that is waiting for this one.
	nextCookie = "auth_slack_next"
)

// ContinuePath finishes signing in to an app once the person has a session. It
// is only reachable by a redirect from the app's request.
const ContinuePath = "/authorize/continue"

// waitingApp returns next if it goes back to an app's sign-in, and "" for
// anything else, so it can't redirect to another site.
func waitingApp(next string) string {
	if len(next) <= 256 && strings.HasPrefix(next, ContinuePath+"?") {
		return next
	}
	return ""
}

type SlackConfig struct {
	ClientID     string
	ClientSecret string
	// TeamID is the only workspace allowed to sign in.
	TeamID string
	// PublicURL is where browsers reach the sign-in site, used for the redirect
	// URL.
	PublicURL string
	// AccountURL is where people go when no app is waiting for them.
	AccountURL string
	// ClientIPHeader is trusted for the client's address when set.
	ClientIPHeader string
}

// Slack implements Sign in with Slack, which is OpenID Connect and works on
// free workspaces. Unknown Slack users get an account. One whose verified email
// matches an account is linked to it. Linking an account whose email was never
// verified drops its password and sessions, since whoever set them may not own
// the email.
type Slack struct {
	cfg     func() SlackConfig
	pool    *pgxpool.Pool
	q       *db.Queries
	cookies Cookies
	client  *http.Client
	baseURL string
	tests   *slackTests
}

func NewSlack(pool *pgxpool.Pool, cfg func() SlackConfig, cookies Cookies) *Slack {
	return &Slack{
		cfg:     cfg,
		pool:    pool,
		q:       db.New(pool),
		cookies: cookies,
		client:  &http.Client{Timeout: 10 * time.Second},
		baseURL: "https://slack.com",
		tests:   newSlackTests(),
	}
}

func (c SlackConfig) redirectURL() string {
	return c.PublicURL + "/auth/slack/callback"
}

func (s *Slack) signInError(w http.ResponseWriter, r *http.Request, msg, next string) {
	to := "/login?error=" + url.QueryEscape(msg)
	if next != "" {
		to += "&next=" + url.QueryEscape(next)
		// Someone already signed in is only here because the app asked for it.
		// Without this, the page would move on before showing the error.
		if s.cookies.token(r.Context(), r.Header) != "" {
			to += "&again=1"
		}
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// errSlackOff is shown when an admin turned Slack off after the sign-in page
// loaded.
const errSlackOff = "Sign in with Slack is turned off."

func (s *Slack) Login(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg()
	next := waitingApp(r.URL.Query().Get("next"))
	if cfg.ClientID == "" {
		s.signInError(w, r, errSlackOff, next)
		return
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		http.Error(w, "could not start sign-in", http.StatusInternalServerError)
		return
	}
	state := base64.RawURLEncoding.EncodeToString(raw)
	http.SetCookie(w, s.stateCookie(state, 600))
	if invite := r.URL.Query().Get("invite"); invite != "" && len(invite) <= 128 {
		http.SetCookie(w, s.cookie(inviteCookie, invite, 600))
	}
	if next != "" {
		http.SetCookie(w, s.cookie(nextCookie, url.QueryEscape(next), 600))
	} else if _, err := r.Cookie(s.cookies.Name(nextCookie)); err == nil {
		// Left by an app sign-in they gave up on.
		http.SetCookie(w, s.cookie(nextCookie, "", -1))
	}
	http.Redirect(w, r, s.authorizeURL(cfg, state), http.StatusFound)
}

func (s *Slack) authorizeURL(cfg SlackConfig, state string) string {
	q := url.Values{
		"response_type": {"code"},
		"scope":         {"openid profile email"},
		"client_id":     {cfg.ClientID},
		"state":         {state},
		"team":          {cfg.TeamID},
		"redirect_uri":  {cfg.redirectURL()},
	}
	return s.baseURL + "/openid/connect/authorize?" + q.Encode()
}

// Callback finishes sign-in and redirects to the app, or to the login page
// with an error message.
func (s *Slack) Callback(w http.ResponseWriter, r *http.Request) {
	if id, ok := s.tests.take(r.URL.Query().Get("state")); ok {
		s.finishTest(w, r, id)
		return
	}
	var next string
	if c, err := r.Cookie(s.cookies.Name(nextCookie)); err == nil {
		if v, err := url.QueryUnescape(c.Value); err == nil {
			next = waitingApp(v)
		}
		http.SetCookie(w, s.cookie(nextCookie, "", -1))
	}
	fail := func(msg string) { s.signInError(w, r, msg, next) }
	http.SetCookie(w, s.stateCookie("", -1))
	var invite string
	if c, err := r.Cookie(s.cookies.Name(inviteCookie)); err == nil {
		invite = c.Value
		http.SetCookie(w, s.cookie(inviteCookie, "", -1))
	}
	cfg := s.cfg()
	if cfg.ClientID == "" {
		fail(errSlackOff)
		return
	}

	query := r.URL.Query()
	if query.Get("error") != "" {
		fail("Slack sign-in was cancelled.")
		return
	}
	c, err := r.Cookie(s.cookies.Name(stateCookie))
	if err != nil || query.Get("state") == "" ||
		subtle.ConstantTimeCompare([]byte(c.Value), []byte(query.Get("state"))) != 1 {
		fail("Slack sign-in expired. Try again.")
		return
	}

	id, err := s.identity(r.Context(), cfg, query.Get("code"))
	if err != nil {
		slog.Error("slack sign-in", "err", err)
		fail("Could not reach Slack. Try again.")
		return
	}
	if id.TeamID != cfg.TeamID {
		fail("That Slack workspace can't sign in here.")
		return
	}
	ctx := withClient(r.Context(), clientIP(r.RemoteAddr, r.Header, cfg.ClientIPHeader), r.UserAgent())
	if sess, ok, err := s.cookies.RequestSession(ctx, s.q, r.Header); err != nil {
		slog.Error("slack sign-in", "err", err)
		fail("Could not sign in with Slack.")
		return
	} else if ok {
		ctx = withSession(ctx, sess)
	}
	cookie, err := s.signIn(ctx, id, invite)
	if err != nil {
		var msg userError
		if errors.As(err, &msg) {
			fail(string(msg))
			return
		}
		slog.Error("slack sign-in", "err", err)
		fail("Could not sign in with Slack.")
		return
	}
	http.SetCookie(w, cookie)
	http.SetCookie(w, s.cookies.LastLogin(MethodSlack))
	http.Redirect(w, r, cmp.Or(next, cfg.AccountURL+"/"), http.StatusFound)
}

func (s *Slack) stateCookie(value string, maxAge int) *http.Cookie {
	return s.cookie(stateCookie, value, maxAge)
}

func (s *Slack) cookie(name, value string, maxAge int) *http.Cookie {
	//nolint:gosec // Secure is off only when the app is served over plain HTTP
	return &http.Cookie{
		Name:     s.cookies.Name(name),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cookies.Secure,
		// Lax, not Strict, so the cookie survives the redirect back from Slack.
		SameSite: http.SameSiteLaxMode,
	}
}

type userError string

func (e userError) Error() string { return string(e) }

type slackIdentity struct {
	OK            bool   `json:"ok"`
	Error         string `json:"error"`
	Sub           string `json:"sub"`
	TeamID        string `json:"https://slack.com/team_id"`
	TeamName      string `json:"https://slack.com/team_name"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
}

// identity trades the authorization code for the user's Slack profile. The
// profile comes straight from Slack over TLS, so the ID token is not needed.
func (s *Slack) identity(ctx context.Context, cfg SlackConfig, code string) (slackIdentity, error) {
	form := url.Values{
		"code":          {code},
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"redirect_uri":  {cfg.redirectURL()},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/api/openid.connect.token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return slackIdentity{}, fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		OK          bool   `json:"ok"`
		Error       string `json:"error"`
		AccessToken string `json:"access_token"`
	}
	if err := s.do(req, &token); err != nil {
		return slackIdentity{}, fmt.Errorf("exchange code: %w", err)
	}
	if !token.OK {
		return slackIdentity{}, fmt.Errorf("exchange code: %w", slackError(token.Error))
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/api/openid.connect.userInfo", nil)
	if err != nil {
		return slackIdentity{}, fmt.Errorf("build userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	var id slackIdentity
	if err := s.do(req, &id); err != nil {
		return slackIdentity{}, fmt.Errorf("get user info: %w", err)
	}
	if !id.OK || id.Sub == "" {
		return slackIdentity{}, fmt.Errorf("get user info: %s", id.Error)
	}
	return id, nil
}

func (s *Slack) do(req *http.Request, out any) error {
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("slack returned %s", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (s *Slack) signIn(ctx context.Context, id slackIdentity, invite string) (*http.Cookie, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	user, err := s.findOrCreate(ctx, q, id, invite)
	if err != nil {
		return nil, err
	}
	if user.Disabled {
		return nil, userError("This account is disabled.")
	}
	cookie, err := s.cookies.StartSession(ctx, q, user.ID, MethodSlack)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return cookie, nil
}

func (s *Slack) findOrCreate(ctx context.Context, q *db.Queries, id slackIdentity, invite string) (db.User, error) {
	user, err := q.GetUserByIdentity(ctx, db.GetUserByIdentityParams{Provider: providerSlack, Subject: id.Sub})
	if !errors.Is(err, pgx.ErrNoRows) {
		return user, err
	}
	email := strings.ToLower(strings.TrimSpace(id.Email))
	if id.EmailVerified {
		user, err := q.GetUserByEmail(ctx, email)
		if err == nil {
			details, err := q.GetUserDetails(ctx, user.ID)
			if err != nil {
				return db.User{}, err
			}
			if details.SlackLinked {
				return db.User{}, userError("That email belongs to an account linked to a different Slack user.")
			}
			if !user.EmailVerifiedAt.Valid {
				if err := dropSignIns(ctx, q, user.ID); err != nil {
					return db.User{}, err
				}
				if user, err = q.MarkEmailVerified(ctx, user.ID); err != nil {
					return db.User{}, err
				}
			}
			return user, linkSlack(ctx, q, user.ID, id.Sub)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return db.User{}, err
		}
	}

	username, err := freeUsername(ctx, q, email)
	if err != nil {
		return db.User{}, err
	}
	name := id.Name
	if strings.TrimSpace(name) == "" {
		name = username
	}
	p, err := NormalizeProfile(name, username, email)
	if err != nil {
		return db.User{}, userError("Your Slack profile has no usable email.")
	}
	// Anyone in the workspace may sign up, so this only matters for an invite's
	// groups.
	g, err := grantSignup(ctx, q, signupRules{allowSignup: true}, invite, p.Email, id.EmailVerified)
	if errors.Is(err, errInviteUsed) {
		return db.User{}, userError("This invite link has expired or been used up.")
	}
	if err != nil {
		return db.User{}, err
	}
	user, err = q.CreateUser(ctx, db.CreateUserParams{
		Name: p.Name, Username: p.Username, Email: p.Email,
	})
	if DuplicateError(err) != nil {
		return db.User{}, userError("An account with your Slack email already exists. Sign in with your password instead.")
	}
	if err != nil {
		return db.User{}, err
	}
	if err := linkSlack(ctx, q, user.ID, id.Sub); err != nil {
		return db.User{}, err
	}
	if err := g.record(ctx, q, user.ID); err != nil {
		return db.User{}, err
	}
	if !id.EmailVerified {
		return user, nil
	}
	return q.MarkEmailVerified(ctx, user.ID)
}

func linkSlack(ctx context.Context, q *db.Queries, userID uuid.UUID, slackID string) error {
	err := q.AddIdentity(ctx, db.AddIdentityParams{Provider: providerSlack, Subject: slackID, UserID: userID})
	if err != nil {
		return fmt.Errorf("link slack: %w", err)
	}
	return nil
}

var usernameStrip = regexp.MustCompile(`[^a-z0-9_.-]`)

// freeUsername derives an unused username from the email's local part.
func freeUsername(ctx context.Context, q *db.Queries, email string) (string, error) {
	base := strings.TrimLeft(usernameStrip.ReplaceAllString(strings.ToLower(strings.Split(email, "@")[0]), ""), "_.-")
	if len(base) < 2 {
		base = "user"
	}
	base = base[:min(len(base), 28)]
	for i := 1; i < 1000; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s%d", base, i)
		}
		taken, err := q.UsernameExists(ctx, name)
		if err != nil {
			return "", fmt.Errorf("check username: %w", err)
		}
		if !taken {
			return name, nil
		}
	}
	return "", fmt.Errorf("no free username for %q", base)
}
