# Auth by Wisconsin AUV

![Groups in Wisconsin AUV Auth, with their members, apps, and roles](docs/hero.png)

Finally, single sign-on that's easy to use.

## Why

There's no shortage of OpenID Connect providers, but they all make you learn complicated configuration, and none of them get the UI/UX right.
Auth is powerful but simple enough for non-technical people to manage, effortless to sign in to, and has a developer experience no other provider matches.

## Features

**For everyone**
- **Flexible sign-in options.** Use a passkey, password, emailed code, or Slack.
- **Sign out everywhere.** Apps with back-channel logout are told immediately when you sign out or lose access.
- **Shared preferences.** Apps can share settings like your theme or accessability preferences.

**For admins**
- **Groups and roles.** See a group's members, apps, and roles together. Override access or a role per person.
- **Invites.** Share an invite link or pre-approve a list of emails.
- **Admin panel.** Manage users, sessions, and backups, add custom profile fields like graduation year, and review the audit log.
- **OpenID conformant.** Passes the full OpenID Connect [conformance suite](/conformance).

**For developers**
- **OpenID Connect.** Works with any app that supports it.
- **Test accounts.** On localhost, sign in as any role with one click, or from a link for scripts and coding agents.

## Quick start

### Production
To run it in production, read [DEPLOYING.md](DEPLOYING.md).

### Development
Install the tools in [CONTRIBUTING.md](CONTRIBUTING.md#getting-set-up) first.

```sh
cp .env.example .env   # then set AUTH_ENCRYPTION_KEY to the output of `openssl rand -base64 32`
just setup
just dev      # Postgres :5432
just api      # :8080
just web      # :5173
# make yourself an admin account
just auth user create you@example.com --name "Your Name" --username you --admin
# run an app to try signing in to
just testapp  # :3002
```

Sign in at `http://localhost:5173`. Accounts and the admin panel are at `http://id.localhost:5173`.


## Connect an app

Add it on the Apps page of the admin panel, or run:

```sh
just auth app create "My app" --redirect-uri http://localhost:3000/callback
```

Either way you get an issuer, client ID, and client secret to put in the app. You'll need to choose who can use it in the admin panel. [`api/cmd/testapp`](api/cmd/testapp) is a small working example.


## License

Copyright © 2026 Wisconsin Autonomous Underwater Vehicles, Camden Rush, and contributors.

Code released under the [MIT License](./LICENSE.md).
