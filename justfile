set dotenv-load

default:
    @just --list

# generate protobuf code for Go and TS, sqlc queries for Go, and the email templates
gen:
    cd proto && buf lint && buf generate
    cd api && sqlc generate
    cd emails && pnpm build

# install dependencies for every project
setup:
    cd web && pnpm install
    cd emails && pnpm install
    cd api && go mod download

# start Postgres, then run api and web on the host
dev:
    docker compose -f deploy/docker-compose.yml up -d postgres
    @echo "Postgres :5432. Run 'just api' and 'just web' in separate shells."

api:
    cd api && go run -ldflags "-X main.version=$(git describe --tags --always --dirty)" ./cmd/api

web:
    cd web && pnpm dev

# run a server command against the dev database, like `just auth user create you@wisc.edu --name "Your Name" --username you --admin`
[positional-arguments]
auth *args:
    cd api && go run ./cmd/api "$@"

# run an app on :3002 to try signing in to
testapp:
    [ -s .testapp.json ] || just auth app create "Test app" --redirect-uri http://localhost:3002/callback --logout-uri http://localhost:3002/ --backchannel-logout-uri http://localhost:3002/backchannel-logout --open --json > .testapp.json
    cd api && go run ./cmd/testapp ../.testapp.json

# run the OpenID conformance suite in Docker, or only modules named like the arguments
conformance *args:
    conformance/run.sh {{args}}

# preview the email templates on :3001
emails:
    cd emails && pnpm dev

# run the full stack using the image from `just build`
up version="dev":
    AUTH_VERSION={{version}} docker compose -f deploy/docker-compose.yml --profile app up -d

down:
    docker compose -f deploy/docker-compose.yml --profile app down

# lint everything
lint:
    cd proto && buf lint
    cd api && golangci-lint run
    cd web && pnpm lint && pnpm format:check
    cd emails && pnpm typecheck && pnpm format:check

# auto-format everything
fmt:
    cd api && golangci-lint fmt
    cd web && pnpm format
    cd emails && pnpm format

test:
    cd api && go test ./...
    cd web && pnpm test

# build the api image, which bundles the web app
build version="dev":
    docker build --pull -f deploy/api.Dockerfile --build-arg VERSION=$(git describe --tags --always --dirty) -t auth-api:{{version}} .
