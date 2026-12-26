package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/app"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
)

type newApp struct {
	settings app.Settings
	open     bool
	asJSON   bool
}

func parseCreateApp(args []string) (n newApp, err error) {
	fs := flag.NewFlagSet("app create", flag.ContinueOnError)
	list := func(to *[]string) func(string) error {
		return func(v string) error {
			*to = append(*to, v)
			return nil
		}
	}
	fs.Func("redirect-uri", "", list(&n.settings.SignInURIs))
	fs.Func("logout-uri", "", list(&n.settings.SignOutURIs))
	fs.StringVar(&n.settings.BackchannelLogoutURI, "backchannel-logout-uri", "", "")
	noPKCE := fs.Bool("no-pkce", false, "")
	fs.BoolVar(&n.open, "open", false, "")
	fs.BoolVar(&n.asJSON, "json", false, "")
	n.settings.Name, err = parseOne(fs, args)
	n.settings.RequirePKCE = !*noPKCE
	return n, err
}

func createAppCommand(ctx context.Context, args []string) error {
	n, err := parseCreateApp(args)
	if err != nil {
		return err
	}
	pool, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	a, secret, err := app.Create(ctx, pool, n.settings, n.open)
	if err != nil {
		return err
	}
	return printApp(os.Stdout, n.asJSON, config.PublicURL(config.Env), a.ID.String(), secret)
}

func printApp(w io.Writer, asJSON bool, issuer, id, secret string) error {
	if asJSON {
		return json.NewEncoder(w).Encode(map[string]string{"issuer": issuer, "client_id": id, "client_secret": secret})
	}
	_, err := fmt.Fprintf(w, `Issuer         %s
Client ID      %s
Client secret  %s

The secret isn't shown again.
`, issuer, id, secret)
	return err
}
