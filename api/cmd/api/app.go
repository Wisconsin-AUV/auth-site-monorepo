package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/config"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/openid"
)

func parseCreateApp(args []string) (app openid.NewApp, asJSON bool, err error) {
	fs := flag.NewFlagSet("app create", flag.ContinueOnError)
	list := func(to *[]string) func(string) error {
		return func(v string) error {
			*to = append(*to, v)
			return nil
		}
	}
	fs.Func("redirect-uri", "", list(&app.SignInURIs))
	fs.Func("logout-uri", "", list(&app.SignOutURIs))
	noPKCE := fs.Bool("no-pkce", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	app.Name, err = parseOne(fs, args)
	app.RequirePKCE = !*noPKCE
	return app, asJSON, err
}

func createAppCommand(ctx context.Context, args []string) error {
	n, asJSON, err := parseCreateApp(args)
	if err != nil {
		return err
	}
	pool, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	app, secret, err := openid.CreateApp(ctx, pool, n)
	if err != nil {
		return err
	}
	return printApp(os.Stdout, asJSON, config.PublicURL(config.Env), app.ID.String(), secret)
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
