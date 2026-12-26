package openid

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/zitadel/oidc/v3/pkg/crypto"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	// SignOutQueue is apart from other jobs, so a slow app can't hold them up.
	SignOutQueue = "sign_out"
	// SignOutWorkers mostly wait for apps to answer.
	SignOutWorkers = 50

	relayInterval  = time.Second
	logoutTokenTTL = 2 * time.Minute
	appTimeout     = 5 * time.Second
	// maxPerApp keeps an app that hangs from taking every worker. Sign-outs over
	// it wait for slotWait, which is plenty if the app answers, then make room
	// for other apps' until snooze is over.
	maxPerApp = 10
	slotWait  = 500 * time.Millisecond
	snooze    = 10 * time.Second
	// signOutAttempts spreads over about four hours. After that, the app still
	// finds out when it can't refresh.
	signOutAttempts = 10
)

// SignOutArgs is a job that tells one app that one session has ended.
type SignOutArgs struct {
	AppID     uuid.UUID `json:"app_id"`
	UserID    uuid.UUID `json:"user_id"`
	SessionID uuid.UUID `json:"session_id"`
}

func (SignOutArgs) Kind() string { return "sign_out" }

func (SignOutArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: SignOutQueue, MaxAttempts: signOutAttempts}
}

// RelaySignOuts makes a job of each sign-out the database records, until ctx
// ends. The database can't make them itself, since the job tables are River's.
func (p *Provider) RelaySignOuts(ctx context.Context, jobs *river.Client[pgx.Tx]) {
	tick := time.NewTicker(relayInterval)
	defer tick.Stop()
	failing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		err := p.relaySignOuts(ctx, jobs)
		if err != nil && !failing && ctx.Err() == nil {
			slog.ErrorContext(ctx, "queue sign-outs; trying again until it works", "err", err)
		}
		failing = err != nil
	}
}

func (p *Provider) relaySignOuts(ctx context.Context, jobs *river.Client[pgx.Tx]) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := p.q.WithTx(tx).TakeSignOuts(ctx)
	if err != nil {
		return fmt.Errorf("take sign-outs: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	params := make([]river.InsertManyParams, len(rows))
	for i, r := range rows {
		params[i].Args = SignOutArgs(r)
	}
	if _, err := jobs.InsertManyTx(ctx, tx, params); err != nil {
		return fmt.Errorf("queue sign-outs: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// SignOutWorker tells apps about sign-outs, as in OpenID Connect Back-Channel
// Logout. The library makes the message but doesn't send it.
type SignOutWorker struct {
	river.WorkerDefaults[SignOutArgs]
	p      *Provider
	client *http.Client

	mu sync.Mutex
	// busy has a slot for each sign-out an app is being told of.
	busy map[uuid.UUID]chan struct{}
}

func NewSignOutWorker(p *Provider) *SignOutWorker {
	return &SignOutWorker{p: p, busy: map[uuid.UUID]chan struct{}{}, client: &http.Client{
		Timeout: appTimeout,
		// The message is only for the address an admin entered.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// slot waits for one of the app's slots. ok is false if they stay taken.
func (w *SignOutWorker) slot(ctx context.Context, app uuid.UUID) (free func(), ok bool) {
	w.mu.Lock()
	slots, ok := w.busy[app]
	if !ok {
		slots = make(chan struct{}, maxPerApp)
		w.busy[app] = slots
	}
	w.mu.Unlock()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, true
	case <-time.After(slotWait):
	case <-ctx.Done():
	}
	return nil, false
}

func (w *SignOutWorker) Work(ctx context.Context, job *river.Job[SignOutArgs]) error {
	row, err := w.p.q.GetApp(ctx, job.Args.AppID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && row.App.BackchannelLogoutUri == "" {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	free, ok := w.slot(ctx, job.Args.AppID)
	if !ok {
		return river.JobSnooze(snooze)
	}
	defer free()
	token, err := w.p.logoutToken(job.Args)
	if err != nil {
		return err
	}
	body := url.Values{"logout_token": {token}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, row.App.BackchannelLogoutUri, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "wisconsin-auv-auth")
	res, err := w.client.Do(req)
	if err != nil {
		return fmt.Errorf("tell %s: %w", row.App.Name, err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4<<10))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("tell %s: it answered %s", row.App.Name, res.Status)
	}
	return nil
}

// logoutToken is made for each attempt, so it's never too old to accept.
func (p *Provider) logoutToken(a SignOutArgs) (string, error) {
	key := p.keys.current()
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: key.SignatureAlgorithm(), Key: jose.JSONWebKey{Key: key.private, KeyID: key.ID()}},
		(&jose.SignerOptions{}).WithType("logout+jwt"),
	)
	if err != nil {
		return "", fmt.Errorf("logout token signer: %w", err)
	}
	token, err := crypto.Sign(oidc.NewLogoutTokenClaims(
		p.opts.Issuer, a.UserID.String(), oidc.Audience{a.AppID.String()},
		time.Now().Add(logoutTokenTTL), uuid.NewString(), a.SessionID.String(), 0,
	), signer)
	if err != nil {
		return "", fmt.Errorf("sign logout token: %w", err)
	}
	return token, nil
}

// UpkeepInterval is how often UpkeepArgs should run.
const UpkeepInterval = time.Hour

// UpkeepArgs is a job that makes and drops signing keys when they're due, and
// ends the sessions that ran out.
type UpkeepArgs struct{}

func (UpkeepArgs) Kind() string { return "openid_upkeep" }

func (UpkeepArgs) InsertOpts() river.InsertOpts {
	// The next one makes up for a failure.
	return river.InsertOpts{MaxAttempts: 1}
}

type UpkeepWorker struct {
	river.WorkerDefaults[UpkeepArgs]
	keys *keyring
	q    *db.Queries
}

func NewUpkeepWorker(p *Provider) *UpkeepWorker { return &UpkeepWorker{keys: p.keys, q: p.q} }

func (w *UpkeepWorker) Work(ctx context.Context, _ *river.Job[UpkeepArgs]) error {
	err := w.q.DeleteExpiredSessions(ctx)
	if err != nil {
		err = fmt.Errorf("delete expired sessions: %w", err)
	}
	// Changes do these too, but can miss someone who is just signing in.
	if lost := w.q.EndLostAppSessions(ctx); lost != nil {
		err = errors.Join(err, fmt.Errorf("end lost sign-ins: %w", lost))
	}
	if saved := w.q.SaveAppSessionRoles(ctx); saved != nil {
		err = errors.Join(err, fmt.Errorf("save roles: %w", saved))
	}
	return errors.Join(err, w.keys.maintain(ctx))
}
