# Contributing to Wisconsin AUV Auth

Read this before opening your first PR.

This project started from [Krill](https://github.com/Wisconsin-AUV/krill-monorepo) and keeps its conventions, so if you've worked on Krill you already know most of this. Read [Code from Krill](#code-from-krill) and [Auth rules](#auth-rules), which are new.

## Getting set up

Install these tools:

| Tool | Used for |
|---|---|
| [Go 1.26+](https://go.dev/dl/) | `api/` |
| [Node 22+](https://nodejs.org) and [pnpm](https://pnpm.io/installation) | `web/`, `emails/` |
| [buf](https://buf.build/docs/installation) | `proto/` codegen |
| [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html) | `api/` query codegen |
| [just](https://github.com/casey/just) | task runner |
| [golangci-lint v2](https://golangci-lint.run/welcome/install/) | Go lint and format |
| Docker | Postgres, images |

You also need access to our private [UI kit](https://github.com/Wisconsin-AUV/ui). `just setup` asks for a GitHub token to install it with: make [one with only `read:packages`](https://github.com/settings/tokens/new?scopes=read:packages&description=Wisconsin+AUV+UI) and paste it in, or put it in `.env` as `GITHUB_PACKAGES_TOKEN`. Run `just ui-login` to change it.

Then:

```sh
cp .env.example .env   # then fill in AUTH_ENCRYPTION_KEY
just setup   # install deps for every project
just dev     # start Postgres
just api
just web     # then open http://id.localhost:5173
just auth user create you@wisc.edu --name "Your Name" --username you --admin
just testapp   # an app to try signing in to, on :3002
```

With `AUTH_TEST_ACCOUNTS=true`, the sign-in page has a test account for each of the app's roles, so you don't need passwords. Coding agents and scripts can run `curl http://localhost:5173/test-accounts` to see the links that do the same.

## Branches

We use a lightweight git-flow with two long-lived branches.

| Branch    | Purpose                                                     |
|-----------|-------------------------------------------------------------|
| `develop` | Integration branch. All feature work merges here.           |
| `master`  | Production. Every commit on `master` is a tagged release.   |

### Short-lived branches

Branch from `develop` unless noted. Name branches `<type>/<short-description>` in kebab-case, using the same types as commit messages. Include the issue number when there is one.

```
feat/app-roles
fix/42-refresh-token-reuse
docs/connecting-grafana
chore/bump-vite
```

| Branch | From      | Merges into                        | Use for                 |
|---|-----------|------------------------------------|-------------------------|
| `feat/*`, `fix/*`, `docs/*`, `refactor/*`, `perf/*`, `test/*`, `build/*`, `chore/*` | `develop` | `develop`                          | Normal work             |
| `release/vX.Y.Z` | `develop` | `master`, then back into `develop` | Preparing a release     |
| `hotfix/vX.Y.Z` | `master`  | `master`, then back into `develop` | Urgent production fixes |

Keep branches small and short-lived. If a PR drags on for more than a few days, you probably have feature creep and should split it. You may want to use [stacked PRs](https://docs.github.com/en/pull-requests/how-tos/stacked-pull-requests).

### Merging

- Feature branches merge into `develop` with a **squash merge**. The squashed commit message must follow Conventional Commits (it is usually the PR title).
- `release/*` and `hotfix/*` merge into `master` with a **merge commit** so the history on `master` maps one-to-one to releases.
- After a release or hotfix lands on `master`, merge `master` back into `develop` so the version bump and any fixes are not lost.
- Delete your branch after it merges.
- Rebase on `develop` to pick up changes. Do not merge `develop` into your feature branch.

### Cutting a release

1. Branch `release/vX.Y.Z` from `develop`.
2. Bump the version (see [Versioning](#versioning)) and update `CHANGELOG.md`.
3. Only bug fixes, docs, and version bumps go on a release branch. No new features.
4. Open a PR into `master`. Once approved, merge it with a merge commit.
5. Tag the merge commit on `master` and push the tag:
   ```sh
   git checkout master && git pull
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```
6. Merge `master` back into `develop`.
7. The tag publishes the image and the GitHub release, with notes from `CHANGELOG.md`. Once it's done, [upgrade the server](DEPLOYING.md#upgrading).

### Hotfixes

1. Branch `hotfix/vX.Y.Z` from `master` (bump the patch version).
2. Fix the bug, bump the version, update `CHANGELOG.md`.
3. PR into `master`, merge, tag, deploy as above.
4. Merge `master` back into `develop`.

### Rolling back

[Upgrade](DEPLOYING.md#upgrading) to the previous version. Database migrations must be backwards compatible with the previous release so a rollback never requires a manual schema change.

## Versioning

We use [Semantic Versioning 2.0.0](https://semver.org). The whole monorepo shares one version, and tags are `vMAJOR.MINOR.PATCH`.

| Bump | When | Commit types that trigger it |
|---|---|---|
| **MAJOR** | Breaking change to the OpenID endpoints or claims, the role API, the protobuf API, or the database in a way that needs manual migration | Any commit with `!` or a `BREAKING CHANGE:` footer |
| **MINOR** | New backwards-compatible feature | `feat` |
| **PATCH** | Backwards-compatible fix | `fix`, `perf` |

Other types (`docs`, `chore`, `refactor`, `test`, `build`, `ci`, `style`) do not bump the version on their own. They ship with the next release.

While we are `0.y.z`, the API is not stable. Breaking changes bump MINOR instead of MAJOR. We move to `1.0.0` once Krill signs in through it in production.

Pre-releases use a suffix: `v0.11.0-rc.1`. Build metadata is not used.

The version lives in:

- `web/package.json` and `emails/package.json` (`version`)
- The Go API receives it at build time from the tag (`-ldflags "-X main.version=..."`)

Bump all of them together on the release branch.

### Changelog

`CHANGELOG.md` follows [Keep a Changelog](https://keepachangelog.com). Add entries under `## [Unreleased]` in the PR that makes the change. On release, rename that section to the new version and date.

## Commit messages

We use [Conventional Commits 1.0.0](https://www.conventionalcommits.org).

```
<type>(<scope>): <subject>

<body>

<footer>
```

### Type

| Type | Use for |
|---|---|
| `feat` | A new feature |
| `fix` | A bug fix |
| `perf` | A performance improvement |
| `refactor` | Code change that neither fixes a bug nor adds a feature |
| `docs` | Documentation only |
| `test` | Adding or fixing tests |
| `build` | Build system, Dockerfiles, dependencies |
| `ci` | CI configuration |
| `chore` | Anything else that does not touch source or tests |
| `style` | Formatting only, no code change |
| `revert` | Reverts a previous commit |

### Scope

Optional but encouraged. Use the area of the repo:

`api`, `web`, `emails`, `proto`, `deploy`, `docs`, or a feature name like `oidc`, `roles`, `groups`, `invite`. Leave it out for changes that span everything.

### Subject

- Imperative case: "add", not "added" or "adds"
- Lowercase first letter, no trailing period
- 72 characters max for the whole first line

### Body

Optional.

### Footer

- `BREAKING CHANGE: <description>` for breaking changes. You can also put `!` after the type or scope: `feat(oidc)!: rename the roles claim`
- `Refs: #123` or `Closes: #123` to link issues

### Examples

```
feat(roles): let a person's own setting override their groups

fix(oidc): cancel every token when a refresh token is reused

Only the reused token was cancelled, so a copied token's replacement
kept working.

Closes: #58

feat(oidc)!: send roles as a list

BREAKING CHANGE: the role claim is replaced by roles. Apps must read
a list.

chore(web): bump vite to 8.3
docs: add Grafana to the app guide
```

### Other commit rules

- One logical change per commit. Do not mix a refactor with a feature.
- Do not hand-edit generated code. Change the `.proto` or `.sql` and run `just gen`.
- Never commit secrets, `.env`, signing keys, or database dumps. This repo is public. `.gitignore` covers the common cases, but check `git status` before committing.

## AI policy

You may use AI tools (ChatGPT/Codex, Claude, Cursor, etc.) to write code, tests, and docs, under two rules.

### AI code is your responsibility

You must understand and be able to justify every line of AI-written code you commit, as if you wrote it yourself. In review, "the AI wrote it" is not an answer. If you cannot explain why a line is there, what it does, and why it is correct, remove it or rewrite it until you can. You are responsible for its bugs, its security, and its licensing.

### Disclose AI use

- **Commits:** add an `Assisted-by:` trailer naming the tool and model to any commit with meaningful AI-written content. Claude Code and other harnesses may automatically append a `Co-Authored-By:` trailer; which satisfies this rule.
  ```
  feat(oidc): rotate signing keys

  Assisted-by: Claude Code (Claude Opus 4.5)
  ```
  For squash merges, keep the trailer in the final squashed commit message.
- **PRs:** fill in the AI disclosure section of the PR template: which tool, and which parts of the change it wrote.

Autocomplete of a line or two does not need disclosure. When in doubt, disclose.

## Pull requests

- PR title follows Conventional Commits. It becomes the squash commit message.
- Target `develop` (or `master` for release and hotfix branches).
- Fill in the PR template, including the AI disclosure.
- Run `just lint` and `just test` before asking for review. CI runs both, and checks that generated code is up to date.
- At least one approving review before merging.
- Keep PRs focused. Under 400 changed lines (excluding generated code and lockfiles) is a good target.
- UI changes include a screenshot or short clip.

## Code standards

### General

- Match the style of the code around you.
- Comments explain why something non-obvious is done. Do not restate the code or narrate history ("added for X", "old version did Y", "TODO later").
- Prefer clear names over comments.
- No dead code or commented-out code.
- Handle errors; do not swallow them.

### Protobuf (`proto/`)

- Follows `buf lint` STANDARD rules.
- Never reuse or renumber a field. Mark removed fields `reserved`.
- `buf breaking` should pass against `master`. If it cannot, the change is breaking and needs a `!`.
- Generated code in `api/gen` and `web/src/gen` is committed so each project builds without buf. Regenerate with `just gen` in the same commit as the `.proto` change.

### Go (`api/`)

- `golangci-lint run` and `golangci-lint fmt` (gofumpt + goimports) must be clean.
- Pass `context.Context` as the first argument to anything that does I/O.
- Wrap errors with context: `fmt.Errorf("load app %s: %w", id, err)`.
- Use `log/slog` for logging.
- SQL lives in `internal/db/queries` and is compiled with sqlc.
- Migrations live in `internal/db/migrations` (goose format) and must be backwards compatible with the previous release.
- Table-driven tests where it makes sense.

### TypeScript / React (`web/`)

- `pnpm lint` (oxlint), `pnpm format:check` (Prettier), and `pnpm typecheck` must pass.
- Strict TypeScript. Usage `any` must include a comment justifying it.
- Function components and hooks only.
- Styling with Tailwind utility classes. No separate CSS files per component.
- Buttons, dialogs, tables, and other shared components come from [`@wisconsin-auv/ui`](https://github.com/Wisconsin-AUV/ui). Change them there, and never copy their source here, since this repo is public.
- Import from `@/` instead of long relative paths.

### Code from Krill

Most of the account, sign-in, and admin code was copied from Krill v0.11.0, and Krill still has its own copy.

- Before writing something new, check whether Krill already has it. Copy it with its tests, then change it.
- Copy files whole in one PR and change them in the next. Squash merging would otherwise hide what we changed. A copy-only PR can go over the 400-line target.
- When you fix a bug in code that came from Krill, check whether Krill has it too, and open a PR or issue there. Report security bugs privately.

### Auth rules

A mistake here reaches every app, so these are stricter than the rest.

- Don't write your own crypto, token, or signature code. Use the OpenID library and the Go standard library.
- Store session tokens, codes, invite tokens, and client secrets only as hashes. Never log them.
- Compare secrets in constant time.
- Sign-in, sign-up, and reset must not reveal whether an account exists, in what they say or how long they take.
- Every RPC needs an entry in the access policy. One without an entry is denied.
- Every change to users, apps, groups, roles, or access writes an audit entry in the same transaction.
- A PR that touches sign-in, tokens, or access rules needs a test for the way it could be abused, not only for the way it should work.
- Run `just conformance` when you change the OpenID provider. It needs Docker and takes about 2 minutes.
- Changing the issuer address, `sub`, or the meaning of a claim breaks connected apps. Treat it as a breaking change.
