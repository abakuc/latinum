#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export PROFILE=${1:?expected aws, cloudflare, gcp or postgres}
case "$PROFILE" in aws|gcp|cloudflare|postgres) ;; *) exit 2 ;; esac
# Refuse overrides before creating a temporary scope or contacting a daemon.
for name in LATINUM_ENDPOINT LATINUM_STORE_URL TIGERBEETLE_ADDRESS AMQP_URL RABBITMQ_URL AWS_ENDPOINT_URL AWS_ENDPOINT_URL_DYNAMODB FIRESTORE_EMULATOR_HOST CLOUDFLARE_API_BASE_URL PGHOST DATABASE_URL; do
  if [[ -n ${!name:-} ]]; then echo "Local fixture refuses $name" >&2; exit 2; fi
done
case "${DOCKER_CONTEXT:-default}" in default) ;; *) echo 'Use a local Docker socket' >&2; exit 2 ;; esac
case "${DOCKER_HOST:-unix:///var/run/docker.sock}" in unix:///*) ;; *) echo 'Remote Docker host refused' >&2; exit 2 ;; esac
if [[ -n ${BUILDX_BUILDER:-} || -n ${BUILDKIT_HOST:-} ]]; then echo 'External builder refused' >&2; exit 2; fi
unset DOCKER_CONTEXT
export DOCKER_HOST=${DOCKER_HOST:-unix:///var/run/docker.sock}
[[ "$(uname -sm)" == "Linux x86_64" ]] || exit 2
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp local/{compose.yaml,store.ts,object.mjs,package.json,package-lock.json,.dockerignore,Dockerfile} "$work/"
# The postgres socket directory sits inside the private work directory. The
# server's own user must create its socket there; the work directory is 0700.
if [[ "$PROFILE" == postgres ]]; then mkdir "$work/control" && chmod 0777 "$work/control"; fi
mkdir "$work/authority"
mkdir "$work/comparison"
cp comparison/{domain,providers}.mjs "$work/comparison/"
go build -trimpath -o "$work/comparison/check" ./comparison/runner
cp conformance/authority/{fixture.mjs,schema.cedarschema,transfer.cedar} "$work/authority/"
cp local/{broker.test.mjs,broker.yaml,upstream.yaml,consumer-login.mjs,login.mjs,approval.mjs,directory.json} "$work/"
export COMPOSE_PROJECT_NAME="latinum-${PROFILE}-$(basename "$work" | tr "[:upper:]" "[:lower:]" | tr -dc "a-z0-9")"
compose() { docker compose -f "$work/compose.yaml" --profile "$PROFILE" "$@"; }
cleanup() {
  status=$?
  trap - EXIT
  if [[ -n ${gateway:-} ]]; then kill "$gateway" 2>/dev/null || true; wait "$gateway" || true; fi
  while read -r worker; do if [[ -n $worker ]]; then docker stop -t 6 "$worker" >/dev/null; fi; done < <(docker ps -q --filter "label=latinum.project=$COMPOSE_PROJECT_NAME")
  if (( status )); then compose logs --no-color --tail 50 demo store ledger broker || true; fi
  compose down -v --remove-orphans --timeout 5
  for kind in container volume network; do
    ids=$(docker "$kind" ls -q --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME")
    [[ -z "$ids" ]] || exit 1
  done
  if ((status==0)); then docker image rm "$COMPOSE_PROJECT_NAME-fixture" >/dev/null; elif docker image inspect "$COMPOSE_PROJECT_NAME-fixture" >/dev/null 2>&1; then docker image rm "$COMPOSE_PROJECT_NAME-fixture" >/dev/null; fi
  [[ -z $(docker container ls -aq --filter "label=latinum.project=$COMPOSE_PROJECT_NAME") ]] || exit 1
  rm -rf "$work"
  echo "Cleaned $COMPOSE_PROJECT_NAME"
  exit "$status"
}
curl -fsSL --retry 3 -o "$work/tb.zip" https://github.com/tigerbeetle/tigerbeetle/releases/download/0.18.1/tigerbeetle-x86_64-linux.zip
echo "9e8f2cd6e0e4b80a846caf73ec3e881cc3dae92f1196e136caab358124d29a49  $work/tb.zip" | sha256sum -c -
unzip -p "$work/tb.zip" tigerbeetle > "$work/tigerbeetle"
chmod 755 "$work/tigerbeetle"
cargo +1.85.1 build --manifest-path core/Cargo.toml --locked --release --target wasm32-unknown-unknown
cp core/target/wasm32-unknown-unknown/release/latinum_decisions.wasm "$work/decisions.wasm"
cp "$work/decisions.wasm" "$work/comparison/decisions.wasm"
if [[ ${2:-} == --consumer ]]; then
  sed -i "s/^    build: \.$/    build: {context: ., target: consumer}/" "$work/compose.yaml"
  sed -i '/^  store:$/a\    environment: {LATINUM_CONSUMER: "1"}' "$work/compose.yaml"
  trap cleanup EXIT
  compose build store
  source local/consumer.sh
  exit 0
fi
LATINUM_WASM="$work/decisions.wasm" go test -count=1 ./cmd/demo
go build -trimpath -o "$work/demo" ./cmd/demo
go build -trimpath -o "$work/sandbox" ./cmd/sandbox
sha256sum "$work"/{demo,tigerbeetle,decisions.wasm}
compose build store
trap cleanup EXIT
if [[ ${2:-} == --serve || ${2:-} == --compare || ${2:-} == --neutral || ${2:-} == --preview ]]; then source local/profile.sh; exit 0; fi
compose up --no-build --pull missing --abort-on-container-exit --exit-code-from demo
compose logs --no-color --no-log-prefix store > "$work/store-activity"
for tenant in north south; do grep -F "tenant comparison $tenant/gbp one conditional winner, retry refused, 6000 charged" "$work/store-activity"; done
compose logs --no-color --no-log-prefix store | grep -E "^authority(-snapshot)? " > "$work/observations"
test "$(wc -l < "$work/observations")" -eq 2
cat "$work/observations"
if [[ -n ${GITHUB_OUTPUT:-} ]]; then
  sed -n "s/^authority-snapshot //p" "$work/observations" > "$work/snapshot.json"
  test "$(wc -l < "$work/snapshot.json")" -eq 1
  printf "snapshot=%s\n" "$(base64 -w0 "$work/snapshot.json")" >> "$GITHUB_OUTPUT"
fi
# The pinned Go client may infer ErrCredentials on an interrupted handshake.
# Require the broker itself to attest the failed login in this fresh scope.
compose logs --no-color broker > "$work/broker.log"
grep -F "PLAIN login refused: user 'fixture' - invalid credentials" "$work/broker.log" >/dev/null
echo "Verified RabbitMQ authentication refusal in $COMPOSE_PROJECT_NAME"
