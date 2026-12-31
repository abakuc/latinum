# Sourced inside run.sh, under its endpoint checks and cleanup trap.
services=(store)
if [[ "$PROFILE" != cloudflare ]]; then services+=("$PROFILE"); fi
compose up -d --no-build --pull missing "${services[@]}"
export LATINUM_BROKER
LATINUM_BROKER=$(compose ps -q broker)
# On postgres the host gateway keeps its control plane in PostgreSQL, reached
# through the socket directory that run.sh created in the private work directory.
if [[ "$PROFILE" == postgres ]]; then export LATINUM_CONTROL_SOCKET="$work/control"; fi
for i in {1..100}; do
  if compose exec -T store node -e 'fetch("http://127.0.0.1:8888/ready").then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))'; then break; fi
  sleep 1
done
compose exec -T store node -e 'fetch("http://127.0.0.1:8888/ready").then(r=>process.exit(r.ok?0:1))'
compare_batches() {
  # The batch writer with this profile's store and its own replica.
  GOWORK=off go test -c -o "$work/batch.test" ./internal/batch
  docker run --rm --pull=never --network "container:$LATINUM_BROKER" \
    --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
    --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
    --mount "type=bind,src=$work/batch.test,dst=/batch.test,readonly" \
    -e LATINUM_ENGINE=/app/tigerbeetle -e LATINUM_STORE=http://127.0.0.1:8888 \
    "$COMPOSE_PROJECT_NAME-fixture" /batch.test -test.run '^TestEngine$' -test.v -test.timeout=120s
}
compare_ledger() {
  # Build in isolation. No business definitions, sandbox, UI or generated assets.
  neutral="$work/neutral"
  mkdir -p "$neutral/cmd"
  cp go.mod go.sum "$neutral/"
  cp -R cmd/ledger "$neutral/cmd/"
  mkdir "$neutral/internal"
  cp -R internal/batch "$neutral/internal/"
  (
    cd "$neutral"
    export GOWORK=off
    go list -deps ./cmd/ledger
    go build -trimpath -o ledger ./cmd/ledger
    go test -c -o ledger.test ./cmd/ledger
    sha256sum ledger ledger.test
  )
  GOWORK=off go build -trimpath -o "$work/energy" ./cmd/energy
  docker run --rm --pull=never --network "container:$LATINUM_BROKER" \
    --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
    --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
    --mount "type=bind,src=$neutral/ledger.test,dst=/ledger.test,readonly" \
    --mount "type=bind,src=$neutral/ledger,dst=/ledger,readonly" \
    --mount "type=bind,src=$work/energy,dst=/energy,readonly" \
    --mount "type=bind,src=$PWD/domains/energy/ev01.json,dst=/ev01.json,readonly" \
    -e EV01_BINARY=/energy -e EV01_TRACE=/ev01.json -e LATINUM_NEUTRAL_PROFILE=1 \
    "$COMPOSE_PROJECT_NAME-fixture" /ledger.test -test.run '^(TestConnected|TestEV01ProcessRecovery)$' -test.v -test.timeout=240s
}
if [[ "$2" == --neutral ]]; then compare_ledger; return; fi
npm ci --prefix comparison --ignore-scripts --no-audit --no-fund
npm run --prefix comparison build
cp "$work/decisions.wasm" comparison/
cp "$work/comparison/check" comparison/
export LATINUM_TOOLS="$work/tools"
mkdir -m 700 "$LATINUM_TOOLS"
cp local/profile-worker.sh "$LATINUM_TOOLS/sandbox"
go build -trimpath -o "$LATINUM_TOOLS/terminal" ./cmd/terminal
if [[ "$2" == --compare ]]; then
  LATINUM_WASM="$work/decisions.wasm" go test -count=1 -run "^TestTemplate" -v ./approval
  go test -c -o "$work/registration.test" ./cmd/sandbox
  docker run --rm --pull=never --network "container:$LATINUM_BROKER" \
    --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
    --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
    --mount "type=bind,src=$work/registration.test,dst=/registration.test,readonly" \
    -e LATINUM_REGISTRATION_PROFILE=1 -e LATINUM_WASM=/app/decisions.wasm \
    "$COMPOSE_PROJECT_NAME-fixture" /registration.test -test.run '^TestRegistration$' -test.v -test.timeout=90s
  # Before any sandbox uses the projection queue: real broker, store and replica.
  go test -c -o "$work/cdc.test" ./internal/cdc
  docker run --rm --pull=never --network "container:$LATINUM_BROKER" \
    --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
    --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
    --mount "type=bind,src=$work/cdc.test,dst=/cdc.test,readonly" \
    -e LATINUM_CDC_PROFILE=1 \
    "$COMPOSE_PROJECT_NAME-fixture" /cdc.test -test.run '^TestConnectedDeadLetters$' -test.v -test.timeout=120s
  # The released engine at every kind of stored position, and killed bridges.
  docker run --rm --pull=never --network "container:$LATINUM_BROKER" \
    --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
    --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
    --mount "type=bind,src=$work/cdc.test,dst=/cdc.test,readonly" \
    -e LATINUM_CDC_PROFILE=1 \
    "$COMPOSE_PROJECT_NAME-fixture" /cdc.test -test.run '^TestConnectedBridge$' -test.v -test.timeout=240s
  if [[ "$PROFILE" == postgres ]]; then
    # Guarded control-plane writes raced on the real server, with negative controls.
    node --test comparison/control.test.mjs
    # Kill the sender between the uncertain entry and the send, and after the send.
    # Then refuse, close and settle past a release on a real disposable ledger.
    docker run --rm --pull=never --network "container:$LATINUM_BROKER" \
      --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
      --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
      --mount "type=bind,src=$work/registration.test,dst=/control.test,readonly" \
      -e LATINUM_CONTROL_PROFILE=1 -e LATINUM_TIGERBEETLE=/app/tigerbeetle -e LATINUM_WASM=/app/decisions.wasm \
      "$COMPOSE_PROJECT_NAME-fixture" /control.test -test.run '^(TestJournalCrash|TestControlGuards|TestRefusalRecord|TestRefusalLedger)$' -test.v -test.timeout=240s
  fi
  # Refuse, close and settle past a release with the provider event feed
  # running into this profile's broker and store. The control store is
  # PostgreSQL on postgres and SQLite otherwise, as for the sender.
  control=""
  if [[ "$PROFILE" == postgres ]]; then control=1; fi
  docker run --rm --pull=never --network "container:$LATINUM_BROKER" \
    --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
    --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
    --mount "type=bind,src=$work/registration.test,dst=/refusal.test,readonly" \
    -e LATINUM_CONTROL_PROFILE="$control" -e LATINUM_REFUSAL_PROFILE="$PROFILE" \
    -e LATINUM_TIGERBEETLE=/app/tigerbeetle -e LATINUM_WASM=/app/decisions.wasm \
    "$COMPOSE_PROJECT_NAME-fixture" /refusal.test -test.run '^TestRefusalProvider$' -test.v -test.timeout=240s
  node comparison/team.cjs
  compare_ledger
  compare_batches
else
  # A fresh replica, scoped invitation directory and fresh stores share one lifetime.
  home="$work/lab"
  mkdir -m 700 "$home"
  node comparison/server.mjs "$home" --connected &
  gateway=$!
  for i in {1..100}; do
    kill -0 "$gateway"
    if [[ -f "$home/invitations.json" ]] && curl --noproxy '*' -fsS -H 'Host: localhost:8791' http://127.0.0.1:8791/workspaces >/dev/null 2>&1; then break; fi
    sleep .1
  done
  kill -0 "$gateway"
  echo "Disposable $PROFILE sandbox at http://localhost:8791"
  echo "Invitations $home/invitations.json"
  echo "Viewer $LATINUM_TOOLS/terminal"
  "$LATINUM_TOOLS/sandbox" "$home" &
  if [[ "$2" == --preview ]]; then
    # Wait on the stop request or either service, whichever ends first.
    worker=$!
    while :; do
      kill -0 "$gateway" && kill -0 "$worker" || exit 1
      if [[ -e "$3/stop" ]]; then exit 0; fi
      sleep 1
    done
    exit 1
  fi
  wait -n
fi
