// Package app manages the apps that sign people in through this site: their
// addresses, secrets, and roles.
package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	kindSignIn  = "sign_in"
	kindSignOut = "sign_out"

	maxName = 100
	maxURL  = 2048
	maxURIs = 20
	maxIcon = 64 << 10
)

// Settings is what an admin fills in about an app.
type Settings struct {
	Name string
	// URL is where the app opens. It can be empty.
	URL string
	// Icon is a small image as a data: URL. It can be empty.
	Icon string
	// SignInURIs and SignOutURIs are where the app may have people sent back to.
	SignInURIs  []string
	SignOutURIs []string
	// BackchannelLogoutURI is where the app is told that someone was signed out.
	// It can be empty.
	BackchannelLogoutURI string
	RequirePKCE          bool
}

// clean tidies s and checks it. Its errors are for the person who filled it in.
func (s Settings) clean() (Settings, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || utf8.RuneCountInString(s.Name) > maxName {
		return s, fmt.Errorf("name must be 1 to %d characters", maxName)
	}
	s.URL = strings.TrimSpace(s.URL)
	if s.URL != "" {
		if err := checkURL(s.URL); err != nil {
			return s, err
		}
	}
	s.BackchannelLogoutURI = strings.TrimSpace(s.BackchannelLogoutURI)
	if s.BackchannelLogoutURI != "" {
		if err := checkRedirectURI(s.BackchannelLogoutURI); err != nil {
			return s, err
		}
	}
	if err := checkIcon(s.Icon); err != nil {
		return s, err
	}
	for _, list := range []*[]string{&s.SignInURIs, &s.SignOutURIs} {
		seen := map[string]bool{}
		for _, uri := range *list {
			if uri = strings.TrimSpace(uri); uri != "" {
				seen[uri] = true
			}
		}
		if len(seen) > maxURIs {
			return s, fmt.Errorf("an app can have at most %d addresses of a kind", maxURIs)
		}
		*list = slices.Sorted(maps.Keys(seen))
		for _, uri := range *list {
			if err := checkRedirectURI(uri); err != nil {
				return s, err
			}
		}
	}
	if len(s.SignInURIs) == 0 {
		return s, errors.New("an app needs at least one redirect URI")
	}
	return s, nil
}

// checkRedirectURI keeps codes from being sent anywhere they could be read on
// the way. Plain HTTP is fine on localhost, where they never leave the machine.
func checkRedirectURI(raw string) error {
	if err := checkURL(raw); err != nil {
		return err
	}
	if strings.ContainsAny(raw, "*#") {
		return fmt.Errorf("%q can't have a wildcard or a fragment", raw)
	}
	return nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || u.User != nil || len(raw) > maxURL:
		return fmt.Errorf("%q is not a full address like https://krill.example.com/callback", raw)
	case u.Scheme != "https" && (u.Scheme != "http" || !config.IsLocal(raw)):
		return fmt.Errorf("%q must be HTTPS except on localhost", raw)
	}
	return nil
}

// checkIcon only takes images that can't contain anything but pixels, which
// SVG can.
func checkIcon(icon string) error {
	if icon == "" {
		return nil
	}
	if len(icon) > maxIcon {
		return fmt.Errorf("the icon must be under %d KB", maxIcon>>10)
	}
	for _, kind := range []string{"image/png", "image/jpeg", "image/webp"} {
		if data, ok := strings.CutPrefix(icon, "data:"+kind+";base64,"); ok {
			if raw, err := base64.StdEncoding.DecodeString(data); err == nil && http.DetectContentType(raw) == kind {
				return nil
			}
		}
	}
	return errors.New("the icon must be a PNG, JPEG, or WebP image")
}

// Create adds an app and returns it with its secret, which is only kept as a
// hash. Unless it's open, nobody can use it until they are given access.
func Create(ctx context.Context, pool *pgxpool.Pool, s Settings, open bool) (db.App, string, error) {
	s, err := s.clean()
	if err != nil {
		return db.App{}, "", err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return db.App{}, "", fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	a, secret, err := create(ctx, db.New(tx), s, open)
	if err != nil {
		return db.App{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.App{}, "", fmt.Errorf("commit: %w", err)
	}
	return a, secret, nil
}

func create(ctx context.Context, q *db.Queries, s Settings, open bool) (db.App, string, error) {
	a, err := q.CreateApp(ctx, db.CreateAppParams{
		Name: s.Name, Url: s.URL, Icon: s.Icon, RequirePkce: s.RequirePKCE,
		BackchannelLogoutUri: s.BackchannelLogoutURI, Open: open,
	})
	if err != nil {
		return db.App{}, "", fmt.Errorf("create app: %w", err)
	}
	if err := saveURIs(ctx, q, a, s); err != nil {
		return db.App{}, "", err
	}
	secret, _, err := addSecret(ctx, q, a.ID)
	if err != nil {
		return db.App{}, "", err
	}
	err = record(ctx, q, audit.AppCreate, a, map[string]any{
		"redirect_uris":          s.SignInURIs,
		"sign_out_uris":          s.SignOutURIs,
		"backchannel_logout_uri": s.BackchannelLogoutURI,
		"pkce":                   s.RequirePKCE,
		"open":                   open,
	})
	return a, secret, err
}

func saveURIs(ctx context.Context, q *db.Queries, a db.App, s Settings) error {
	if err := q.DeleteAppRedirectURIs(ctx, a.ID); err != nil {
		return fmt.Errorf("delete redirect uris: %w", err)
	}
	for kind, list := range map[string][]string{kindSignIn: s.SignInURIs, kindSignOut: s.SignOutURIs} {
		for _, uri := range list {
			if err := q.AddAppRedirectURI(ctx, db.AddAppRedirectURIParams{AppID: a.ID, Kind: kind, Uri: uri}); err != nil {
				return fmt.Errorf("add redirect uri: %w", err)
			}
		}
	}
	return nil
}

func record(ctx context.Context, q *db.Queries, action string, a db.App, details any) error {
	return audit.Record(ctx, q, audit.Entry{
		Action:     action,
		TargetType: audit.TargetApp,
		TargetID:   a.ID.String(),
		TargetName: a.Name,
		Details:    details,
	})
}
