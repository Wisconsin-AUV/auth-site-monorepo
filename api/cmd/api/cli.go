package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/attribute"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const usage = `usage:
  auth                                       start the server
  auth user create <email> --name <name> --username <username> [--admin] [--set <attribute>=<value>]
                                             make an account, asking for its password; repeat --set
                                             for more attributes, like --set graduation_year=2027
  auth user role <email or username> <role>  set a user's role here: user or admin
  auth app create <name> --redirect-uri <url> [--logout-uri <url>] [--backchannel-logout-uri <url>]
                         [--no-pkce] [--open] [--json]
                                             connect an app; repeat a redirect or logout URL
                                             to add more, and add --open to let everyone use it`

// runCommand runs a command typed on the server. This is how the first admin
// is made, since sign-up only makes one through an invite's groups.
func runCommand(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New(usage)
	}
	switch args[0] + " " + args[1] {
	case "user create":
		return createCommand(ctx, args[2:])
	case "user role":
		return roleCommand(ctx, args[2:])
	case "app create":
		return createAppCommand(ctx, args[2:])
	}
	return errors.New(usage)
}

// openDatabase also migrates, so a command works before the server has ever
// started.
func openDatabase(ctx context.Context) (*pgxpool.Pool, error) {
	databaseURL, ok := config.Env("AUTH_DATABASE_URL")
	if !ok {
		return nil, errors.New("AUTH_DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// parseOne reads one argument with flags on either side of it. flag stops at
// the first argument that isn't one, so what follows is parsed again.
func parseOne(fs *flag.FlagSet, args []string) (string, error) {
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return "", fmt.Errorf("%w\n%s", err, usage)
	}
	arg := fs.Arg(0)
	if arg == "" {
		return "", errors.New(usage)
	}
	if err := fs.Parse(fs.Args()[1:]); err != nil {
		return "", fmt.Errorf("%w\n%s", err, usage)
	}
	if fs.NArg() > 0 {
		return "", fmt.Errorf("unexpected %q\n%s", fs.Arg(0), usage)
	}
	return arg, nil
}

type newUser struct {
	profile auth.Profile
	admin   bool
	// attributes are written as key=value.
	attributes []string
}

func (n newUser) role() string {
	if n.admin {
		return access.RoleAdmin
	}
	return access.RoleUser
}

func parseCreate(args []string) (newUser, error) {
	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	name := fs.String("name", "", "")
	username := fs.String("username", "", "")
	admin := fs.Bool("admin", false, "")
	var attributes []string
	fs.Func("set", "", func(v string) error {
		if !strings.Contains(v, "=") {
			return errors.New("write it as <attribute>=<value>")
		}
		attributes = append(attributes, v)
		return nil
	})
	email, err := parseOne(fs, args)
	if err != nil {
		return newUser{}, err
	}
	p, err := auth.NormalizeProfile(*name, *username, email)
	if err != nil {
		return newUser{}, err
	}
	return newUser{profile: p, admin: *admin, attributes: attributes}, nil
}

func createCommand(ctx context.Context, args []string) error {
	n, err := parseCreate(args)
	if err != nil {
		return err
	}
	password, err := readPassword()
	if err != nil {
		return err
	}
	pool, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	u, err := createUser(ctx, pool, n, password)
	if err != nil {
		return err
	}
	fmt.Printf("created %s <%s> as %s\n", u.Username, u.Email, n.role())
	return nil
}

// readPassword asks for a password twice without showing it, or takes one line
// when input is piped in. It is never an argument, which would leave it in the
// shell's history and the process list.
func readPassword() (string, error) {
	stdin := int(os.Stdin.Fd()) //nolint:gosec // file descriptors are small
	if !term.IsTerminal(stdin) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("read password: %w", err)
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	ask := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(stdin)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		return string(b), nil
	}
	password, err := ask("Password: ")
	if err != nil {
		return "", err
	}
	again, err := ask("Password again: ")
	if err != nil {
		return "", err
	}
	if password != again {
		return "", errors.New("the passwords don't match")
	}
	return password, nil
}

// message drops the code from an error made for the web app.
func message(err error) error {
	var known *connect.Error
	if errors.As(err, &known) {
		return errors.New(known.Message())
	}
	return err
}

// createUser makes an account whatever the sign-up settings are. Its email
// counts as verified, since whoever runs this controls the server.
func createUser(ctx context.Context, pool *pgxpool.Pool, n newUser, password string) (db.User, error) {
	if err := auth.ValidatePassword(password); err != nil {
		return db.User{}, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return db.User{}, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return db.User{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	u, err := q.CreateUser(ctx, db.CreateUserParams{
		Name: n.profile.Name, Username: n.profile.Username, Email: n.profile.Email,
	})
	if err != nil {
		if dup := auth.DuplicateError(err); dup != nil {
			return db.User{}, message(dup)
		}
		return db.User{}, fmt.Errorf("create user: %w", err)
	}
	if err := q.SetPassword(ctx, db.SetPasswordParams{UserID: u.ID, Hash: hash}); err != nil {
		return db.User{}, fmt.Errorf("set password: %w", err)
	}
	if u, err = q.MarkEmailVerified(ctx, db.MarkEmailVerifiedParams{ID: u.ID, Email: u.Email}); err != nil {
		return db.User{}, fmt.Errorf("verify email: %w", err)
	}
	values, err := attribute.ParseKeys(ctx, q, n.attributes)
	if err != nil {
		return db.User{}, message(err)
	}
	set, err := attribute.Set(ctx, q, u.ID, values)
	if err != nil {
		return db.User{}, err
	}
	details := map[string]any{"email": u.Email, "admin": n.admin}
	if len(set) > 0 {
		details["attributes"] = set
	}
	err = audit.Record(ctx, q, audit.Entry{
		Action:     audit.UserCreate,
		TargetType: audit.TargetUser,
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    details,
	})
	if err != nil {
		return db.User{}, err
	}
	if n.admin {
		if _, err := access.SetSiteRole(ctx, q, u, access.RoleAdmin); err != nil {
			return db.User{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return db.User{}, fmt.Errorf("commit: %w", err)
	}
	return u, nil
}

func roleCommand(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(usage)
	}
	login, role := args[0], args[1]
	if role != access.RoleUser && role != access.RoleAdmin {
		return fmt.Errorf("unknown role %q; use user or admin", role)
	}
	pool, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	u, changed, err := setRole(ctx, pool, login, role)
	if err != nil {
		return err
	}
	if changed {
		fmt.Printf("%s <%s> is now %s\n", u.Username, u.Email, role)
	} else {
		fmt.Printf("%s <%s> is already %s\n", u.Username, u.Email, role)
	}
	return nil
}

// setRole sets the role of the user with login, and reports whether that
// changed anything.
func setRole(ctx context.Context, pool *pgxpool.Pool, login, role string) (db.User, bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return db.User{}, false, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	u, err := q.GetUserByLogin(ctx, strings.ToLower(strings.TrimSpace(login)))
	if errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, false, fmt.Errorf("no user has the email or username %q; make one with `auth user create`", login)
	}
	if err != nil {
		return db.User{}, false, fmt.Errorf("load user: %w", err)
	}
	if u.Disabled {
		return db.User{}, false, fmt.Errorf("%s is deactivated; reactivate them first", u.Email)
	}
	changed, err := access.SetSiteRole(ctx, q, u, role)
	if err != nil {
		return db.User{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.User{}, false, fmt.Errorf("commit: %w", err)
	}
	return u, changed, nil
}
