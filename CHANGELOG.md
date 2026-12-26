# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - 2026-12-25

### Added

- Sign up, verify an email, sign in with a password, an emailed code, or Slack, and reset a password
- Account page for your profile, password, and sessions
- Passkeys: sign in with Touch ID, Windows Hello, a password manager, a phone, or a security key. The pages name the one you have, and admins can remove someone’s
- Admin panel for users, invites, sessions, the audit log, settings, emails, and backups
- `auth user create` and `auth user role` on the server
- Sign in to other apps with OpenID Connect, and connect them with `auth app create`
- Apps, groups, and roles: who can use which app, and as what
- The list of groups shows who’s in each one and what its roles can do, and you can search it by person or app
- Apps send the roles they have to `PUT /api/app/roles`
- Attributes: what admins keep track of about people, such as a graduation year. Invites, approved emails, and `auth user create --set` can fill them in, and each one can be shared with apps
- Preferences that follow people between apps: the theme, and any others that apps send to `PUT /api/app/preferences`. Apps read and change them at `/api/preferences`, and people can on their account page
- Accounts and the admin panel have their own address, `AUTH_ID_URL`
- Apps are told within seconds when someone signs out, is deactivated, or loses access
- Signing keys rotate every 90 days, and admins can replace them right away
- Your password is asked for again before sensitive changes, like making someone an admin
- Emails when your password or email changes
- On localhost, `AUTH_TEST_ACCOUNTS` adds one-click sign-in as a test account with any of an app's roles, and `/test-accounts` has links for scripts and coding agents
- The audit log shows sign-ups and what people change on their own accounts
- Pages load faster: smaller downloads, the session comes with the page, and links load what they open when you point at them
