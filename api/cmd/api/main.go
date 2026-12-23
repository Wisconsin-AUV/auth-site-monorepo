package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/admin"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/attribute"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/backup"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/group"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/health"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/idsite"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/invite"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/logs"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/openid"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/preference"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/seal"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/settings"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/storage"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/testaccount"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/user"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/web"
)

// version is set at build time with -ldflags "-X main.version=$(git
// describe --tags --always --dirty)".
var version = "dev"

// commitVersion names a plain go build by its commit, which Go records when
// building inside the repository.
func commitVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	var rev string
	dirty := false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) < 7 {
		return version
	}
	if dirty {
		return "dev-" + rev[:7] + "-dirty"
	}
	return "dev-" + rev[:7]
}

func main() {
	if len(os.Args) > 1 {
		if err := runCommand(context.Background(), os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if version == "dev" {
		version = commitVersion()
	}
	slog.SetDefault(slog.New(logs.NewHandler(os.Stdout)))

	if err := run(); err != nil {
		slog.Error("api exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	// Everything else can be saved in the database, so it is parsed once
	// the database is reachable.
	databaseURL, ok := config.Env("AUTH_DATABASE_URL")
	if !ok {
		return errors.New("AUTH_DATABASE_URL is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("read AUTH_DATABASE_URL: %w", err)
	}
	// The default is one per CPU, which a few slow requests on a small server
	// would use up. Postgres allows 100.
	poolConfig.MaxConns = max(poolConfig.MaxConns, 20)
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	settingsStore, err := settings.Open(ctx, pool, config.Env)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	// Only env-only fields may be read from cfg. The rest come from live so
	// changes saved in the admin panel apply without a restart.
	cfg := settingsStore.Config()
	cookies := auth.Cookies{Secure: strings.HasPrefix(cfg.PublicURL, "https://")}
	if cookies.Secure && cfg.ClientIPHeader == "" {
		slog.Warn("AUTH_CLIENT_IP_HEADER isn't set, so everyone behind the proxy shares one sign-in limit")
	}
	codeKey, err := seal.Key(cfg.EncryptionKey, "email codes")
	if err != nil {
		return err
	}
	var live atomic.Pointer[runtime]
	settingsStore.OnChange(func(c config.Config) { live.Store(newRuntime(c, cookies, codeKey)) })
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("create river migrator: %w", err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("migrate river: %w", err)
	}
	// Only one API process runs, so a backup still running at boot was cut off
	// by a restart.
	if n, err := db.New(pool).FailInterruptedBackups(ctx); err != nil {
		return fmt.Errorf("fail interrupted backups: %w", err)
	} else if n > 0 {
		slog.Warn("marked interrupted backups as failed", "count", n)
	}
	if ok, err := db.New(pool).AdminExists(ctx); err != nil {
		return fmt.Errorf("check for an admin: %w", err)
	} else if !ok {
		slog.Warn("no admin yet; run `auth user create <your email> --name <name> --username <username> --admin` on the server")
	}

	var store *storage.Store
	if cfg.S3Endpoint != "" {
		store, err = storage.New(storage.Config{
			Endpoint:       cfg.S3Endpoint,
			PublicEndpoint: cfg.S3PublicEndpoint,
			Bucket:         cfg.S3Bucket,
			AccessKey:      cfg.S3AccessKey,
			SecretKey:      cfg.S3SecretKey,
		})
		if err != nil {
			return err
		}
	}

	provider, err := openid.New(ctx, pool, openid.Options{
		Issuer:               cfg.PublicURL,
		EncryptionKey:        cfg.EncryptionKey,
		Cookies:              cookies,
		RequireVerifiedEmail: func() bool { return live.Load().auth.RequireVerifiedEmail },
		ClientIPHeader:       func() string { return live.Load().cfg.ClientIPHeader },
	})
	if err != nil {
		return err
	}

	liveConfig := func() config.Config { return live.Load().cfg }
	workers := river.NewWorkers()
	river.AddWorker(workers, backup.NewWorker(pool, store, databaseURL, liveConfig))
	river.AddWorker(workers, backup.NewScheduleWorker(pool, store, liveConfig))
	river.AddWorker(workers, openid.NewSignOutWorker(provider))
	river.AddWorker(workers, openid.NewUpkeepWorker(provider))
	jobs, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger: slog.Default(),
		Queues: map[string]river.QueueConfig{
			river.QueueDefault:  {MaxWorkers: 1},
			backup.Queue:        {MaxWorkers: 1},
			openid.SignOutQueue: {MaxWorkers: openid.SignOutWorkers},
		},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(river.PeriodicInterval(backup.ScheduleInterval), func() (river.JobArgs, *river.InsertOpts) {
				return backup.ScheduleArgs{}, nil
			}, &river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(openid.UpkeepInterval), func() (river.JobArgs, *river.InsertOpts) {
				return openid.UpkeepArgs{}, nil
			}, &river.PeriodicJobOpts{RunOnStart: true}),
		},
	})
	if err != nil {
		return fmt.Errorf("create job client: %w", err)
	}
	if err := jobs.Start(ctx); err != nil {
		return fmt.Errorf("start jobs: %w", err)
	}
	go provider.RelaySignOuts(ctx, jobs)

	rpcOpts := connect.WithHandlerOptions(rpc.LimitMessages(), connect.WithInterceptors(
		rpc.ErrorInterceptor{},
		auth.NewInterceptor(auth.LookupSessions(db.New(pool)), cookies).
			RequireVerifiedEmail(func() bool { return live.Load().auth.RequireVerifiedEmail }).
			TrustClientIPHeader(func() string { return live.Load().cfg.ClientIPHeader }),
	))
	signInMux, accountMux := http.NewServeMux(), http.NewServeMux()
	// The interceptor decides which site may use which procedure.
	handle := func(path string, h http.Handler) {
		signInMux.Handle(path, h)
		accountMux.Handle(path, h)
	}
	handle(authv1connect.NewHealthServiceHandler(health.NewService(version), rpcOpts))
	authService := auth.NewService(pool, func() auth.Options { return live.Load().auth })
	handle(authv1connect.NewAuthServiceHandler(authService, rpcOpts))
	passkeys, err := auth.NewPasskeyService(authService, cfg.PublicURL)
	if err != nil {
		return err
	}
	handle(authv1connect.NewPasskeyServiceHandler(passkeys, rpcOpts))
	slack := auth.NewSlack(pool, func() auth.SlackConfig { return live.Load().slack }, cookies)
	signInMux.HandleFunc("GET /auth/slack/login", slack.Login)
	signInMux.HandleFunc("GET /auth/slack/callback", slack.Callback)
	signInMux.HandleFunc("PUT /api/app/roles", app.RolesHandler(pool))
	signInMux.HandleFunc("PUT /api/app/preferences", app.PreferencesHandler(pool))
	if cfg.TestAccounts {
		slog.Warn("AUTH_TEST_ACCOUNTS is on, so anyone who can reach this server can sign in as an admin", "guide", cfg.PublicURL+"/test-accounts")
		tests := testaccount.NewService(pool, testaccount.Options{Cookies: cookies, SignInURL: cfg.PublicURL, AccountURL: cfg.IDURL})
		signInMux.Handle(authv1connect.NewTestAccountServiceHandler(tests, rpcOpts))
		tests.Register(signInMux)
	}
	provider.Register(signInMux)
	accounts, err := idsite.New(ctx, pool, idsite.Options{
		SignInURL: cfg.PublicURL, AccountURL: cfg.IDURL, Cookies: cookies, SignIn: signInMux,
	})
	if err != nil {
		return err
	}
	accounts.Register(accountMux)
	mailer := func() email.Sender { return live.Load().auth.Mailer }
	handle(authv1connect.NewUserServiceHandler(user.NewService(pool, authService), rpcOpts))
	handle(authv1connect.NewSessionServiceHandler(user.NewSessionService(pool), rpcOpts))
	handle(authv1connect.NewInviteServiceHandler(invite.NewService(pool, func() invite.Options {
		rt := live.Load()
		return invite.Options{Mailer: rt.auth.Mailer, PublicURL: cfg.PublicURL, TeamName: rt.cfg.TeamName}
	}), rpcOpts))
	handle(authv1connect.NewAppServiceHandler(app.NewService(pool, cfg.PublicURL), rpcOpts))
	handle(authv1connect.NewGroupServiceHandler(group.NewService(pool), rpcOpts))
	handle(authv1connect.NewAttributeServiceHandler(attribute.NewService(pool), rpcOpts))
	handle(authv1connect.NewPreferenceServiceHandler(preference.NewService(pool), rpcOpts))
	handle(authv1connect.NewAccessServiceHandler(access.NewService(pool), rpcOpts))
	handle(authv1connect.NewAuditServiceHandler(audit.NewService(pool), rpcOpts))
	handle(authv1connect.NewAdminServiceHandler(admin.NewService(settingsStore, mailer), rpcOpts))
	handle(authv1connect.NewSettingsCheckServiceHandler(admin.NewSettingsCheck(slack, settingsStore, mailer), rpcOpts))
	handle(authv1connect.NewSigningKeyServiceHandler(openid.NewKeyService(provider), rpcOpts))
	handle(authv1connect.NewDatabaseServiceHandler(backup.NewService(pool, store, jobs, liveConfig), rpcOpts))
	if cfg.WebDir != "" {
		// No method in the pattern: "GET /" would conflict with the RPC routes.
		handle("/", auth.WebApp(web.Handler(cfg.WebDir, authService.PageSession)))
	}
	sites, err := auth.Sites(cfg.PublicURL, cfg.IDURL, signInMux, accountMux, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(version))
	}))
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           rpc.LimitRequests(sites),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	go func() {
		slog.Info("api listening", "addr", cfg.Addr, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("serve", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := jobs.Stop(shutdownCtx); err != nil {
		return fmt.Errorf("stop jobs: %w", err)
	}
	return nil
}

// runtime is what the services need from one version of the config.
type runtime struct {
	cfg   config.Config
	auth  auth.Options
	slack auth.SlackConfig
}

func newRuntime(cfg config.Config, cookies auth.Cookies, codeKey [32]byte) *runtime {
	var mailer email.Sender
	switch {
	case cfg.ResendAPIKey != "":
		mailer = email.NewResend(cfg.ResendAPIKey, cfg.EmailFrom)
	case cfg.LogEmails:
		mailer = email.Log{}
	}
	signupDomain := cfg.SignupEmailDomain
	if cfg.EmailVerification == config.VerifyOff {
		signupDomain = ""
	}
	return &runtime{
		cfg: cfg,
		auth: auth.Options{
			Cookies:              cookies,
			SignInURL:            cfg.PublicURL,
			AccountURL:           cfg.IDURL,
			AllowSignup:          cfg.AllowSignup,
			SignupEmailDomain:    signupDomain,
			RequireVerifiedEmail: cfg.EmailVerification == config.VerifyCode,
			Mailer:               mailer,
			SlackEnabled:         cfg.SlackClientID != "",
			TestAccounts:         cfg.TestAccounts,
			TeamName:             cfg.TeamName,
			ClientIPHeader:       cfg.ClientIPHeader,
			CodeKey:              codeKey,
		},
		slack: auth.SlackConfig{
			ClientID:     cfg.SlackClientID,
			ClientSecret: cfg.SlackClientSecret,
			TeamID:       cfg.SlackTeamID,
			PublicURL:    cfg.PublicURL,
			AccountURL:   cfg.IDURL,

			ClientIPHeader: cfg.ClientIPHeader,
		},
	}
}
