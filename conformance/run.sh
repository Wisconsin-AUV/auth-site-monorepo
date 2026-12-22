#!/usr/bin/env bash
# Runs the OpenID Foundation conformance suite, basic and config profiles,
# against this checkout. Needs Docker, Go, and curl.
#
#   conformance/run.sh                      every module
#   conformance/run.sh prompt max-age       modules with one of these in the name
#   KEEP=1 conformance/run.sh               leave it up to look around afterwards
#
# Logs and screenshots go in conformance/results. PROVIDER_PORT and
# POSTGRES_PORT move the server and its database if those ports are taken.
set -euo pipefail
cd "$(dirname "$0")"

issuer=https://auth.test
redirect=https://localhost.emobix.co.uk:8443/test/a/auth/callback
export PROVIDER_PORT=${PROVIDER_PORT:-18080} POSTGRES_PORT=${POSTGRES_PORT:-18432}
export LOGIN=wemby@wisc.edu PASSWORD=Correct-Horse-9
RUN_AS=$(id -u):$(id -g)
export RUN_AS

work=$(mktemp -d)
server=
cleanup() {
  [[ -z $server ]] || kill "$server" 2>/dev/null || true
  docker compose logs --no-log-prefix suite >results/suite.log 2>&1 || true
  docker compose --profile runner down --volumes --timeout 1 >/dev/null 2>&1
  rm -rf "$work"
}
trap cleanup EXIT

rm -rf results
mkdir -p results

echo "Building"
docker compose up --detach --wait --quiet-pull 2>results/compose.log &
containers=$!
docker compose --progress quiet build runner &
runner=$!
# Built in Docker because it needs a newer Node than some of us have.
docker build --quiet --target web --file ../deploy/api.Dockerfile --tag auth-conformance-web .. >/dev/null &
web=$!
(cd ../api && go build -o "$work/auth" ./cmd/api)
wait "$web"
mkdir "$work/web"
docker run --rm auth-conformance-web tar -C /src/dist -c . | tar -x -C "$work/web"
wait "$runner"
wait "$containers" || { cat results/compose.log; exit 1; }

# The proxy's container reaches the host here, and the rest of the network
# can't.
host=$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}')
export AUTH_API_ADDR=$host:$PROVIDER_PORT
export AUTH_PUBLIC_URL=$issuer
# Nothing here opens it.
export AUTH_ID_URL=https://id.test
export AUTH_DATABASE_URL="postgres://auth:auth@127.0.0.1:$POSTGRES_PORT/auth?sslmode=disable"
export AUTH_WEB_DIR=$work/web
export AUTH_EMAIL_VERIFICATION=domain
AUTH_ENCRYPTION_KEY=$(head -c 32 /dev/urandom | base64)
export AUTH_ENCRYPTION_KEY

printf '%s\n' "$PASSWORD" | "$work/auth" user create "$LOGIN" --name "Victor Wembanyama" --username wemby
CLIENT=$("$work/auth" app create "Conformance 1" --redirect-uri "$redirect" --no-pkce --open --json)
CLIENT2=$("$work/auth" app create "Conformance 2" --redirect-uri "$redirect" --no-pkce --open --json)
export CLIENT CLIENT2

"$work/auth" >results/server.log 2>&1 &
server=$!
curl --silent --fail --output /dev/null --retry 20 --retry-delay 1 --retry-connrefused \
  "http://$AUTH_API_ADDR/healthz" || { cat results/server.log; exit 1; }

status=0
docker compose --progress quiet run --rm --no-deps runner "$@" || status=$?
if [[ -n ${KEEP:-} ]]; then
  read -rp "The suite is at https://localhost.emobix.co.uk:8443. Press Enter to stop. " || true
fi
exit "$status"
