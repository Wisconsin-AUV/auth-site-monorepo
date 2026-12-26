# Deploying

How to run Auth in production. For development, use the [quick start](README.md#quick-start).

We recommend running Auth on its own server. If it goes down, nobody can sign in to any of your apps.

## What you need

- A Linux server with Docker
- Two addresses that point to it, like `auth.example.com` for signing in and `id.example.com` for accounts and the admin panel
  - Changing these after the fact will break big things, choose wisely!
- A reverse proxy with HTTPS, like Caddy or Cloudflare Tunnel
- A [Resend](https://resend.com) account to send emails
- An S3-compatible bucket on another machine or service for backups

## 1. Configure

Pick a version from the [releases](https://github.com/Wisconsin-AUV/auth-site-monorepo/releases). In a new folder, download its Compose file:

```sh
curl -fLO https://raw.githubusercontent.com/Wisconsin-AUV/auth-site-monorepo/vX.Y.Z/deploy/docker-compose.yml
```

Next to it, make a `.env` with:

```sh
AUTH_VERSION=vX.Y.Z
COMPOSE_PROFILES=app       # runs the server along with Postgres

AUTH_PUBLIC_URL=https://auth.example.com
AUTH_ID_URL=https://id.example.com
AUTH_ENCRYPTION_KEY=       # use the output of openssl rand -base64 32
AUTH_POSTGRES_PASSWORD=    # use the output of openssl rand -hex 32
AUTH_CLIENT_IP_HEADER=X-Real-IP    # CF-Connecting-IP with Cloudflare

AUTH_S3_ENDPOINT=https://s3.example.com
AUTH_S3_BUCKET=auth
AUTH_S3_ACCESS_KEY=
AUTH_S3_SECRET_KEY=
```

- **Don't copy `.env.example`.** It's for development, and the server will refuse to start with it here.
- **Reminder to choose `AUTH_PUBLIC_URL` carefully.** Changing it later breaks connected apps and everyone's passkeys.
- **Save `AUTH_ENCRYPTION_KEY` in a password manager,** away from the backups.

[.env.example](.env.example) explains every setting.

## 2. Start it

```sh
docker compose pull
docker compose up -d
curl localhost:8080/healthz    # prints the version
```

Then make yourself an admin account. It asks for a password:

```sh
docker compose exec api auth user create you@example.com --name "Your Name" --username you --admin
```

## 3. Connect the proxy

The server only listens on `127.0.0.1:8080`. Send both addresses there and keep the `Host` header, which is how it tells them apart.

With Caddy:

```
auth.example.com, id.example.com {
	reverse_proxy 127.0.0.1:8080 {
		header_up X-Real-IP {remote_host}
	}
}
```

With Cloudflare Tunnel, send both hostnames to `http://localhost:8080`. Turn off caching and bot challenges for the sign-in address, because apps call it from their servers and can't solve a challenge.

The proxy must always set the header in `AUTH_CLIENT_IP_HEADER` itself. Otherwise people can fake their address and get around sign-in limits.

## 4. Finish in the admin panel

Sign in at `https://id.example.com` and open Settings:

- **Team name:** set your own.
- **Email:** add your Resend key and a from address at a domain you've verified in Resend.
- **Backups:** pick an hour for the daily backup. To test it, click the backup button on the Database page.
- **Slack:** optional. Its redirect URL is `https://auth.example.com/auth/slack/callback`.

## Upgrading

Make a backup on the Database page first. Download the new version's Compose file like in step 1, change `AUTH_VERSION` in `.env`, then run:

```sh
docker compose pull
docker compose up -d
```

The database is updated when the new version starts. To go back, do the same with the previous version.

## Restoring a backup

Use the same `AUTH_ENCRYPTION_KEY` as the server the backup came from. Without it, encrypted data in the backup can't be read.

This replaces everything in the database:

```sh
docker compose up -d --wait postgres
docker compose stop api
docker compose exec postgres dropdb -U auth --force auth
docker compose exec postgres createdb -U auth auth
docker compose exec -T postgres pg_restore -U auth -d auth --exit-on-error < backup.dump
docker compose up -d
```
