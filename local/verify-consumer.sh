#!/usr/bin/env bash
set -euo pipefail
export PROFILE=${1:?profile}
export LATINUM_TEST_HOME
LATINUM_TEST_HOME=$(mktemp -d /tmp/consumer.XXXXXXXX)
log=$(mktemp)
previous=3d24b60554f4b20470a66257e655b51bd64bfb0a
baseline=$(mktemp -d)
trap 'rm -rf "$baseline" "$LATINUM_TEST_HOME"; rm -f "$log"' EXIT
git archive "$previous" go.mod go.sum cmd/ledger | tar -x -C "$baseline"
(cd "$baseline" && go build -trimpath -o previous ./cmd/ledger)
sha256sum "$baseline/previous"
bash local/run.sh "$PROFILE" --consumer "$LATINUM_TEST_HOME" 2 >"$log" 2>&1 &
pid=$!
cleanup() {
  status=$?
  trap - EXIT
  touch "$LATINUM_TEST_HOME/stop"
  wait "$pid" || status=1
  grep -qxE 'Cleaned latinum-[a-z]+-[a-z0-9]+' "$log" || status=1
  grep -E '^(Cleaned |[0-9a-f]{64}  )' "$log" || true
  if ((status)); then tail -60 "$log"; fi
  rm -rf "$LATINUM_TEST_HOME" "$baseline"
  rm -f "$log"
  exit "$status"
}
trap cleanup EXIT
while [[ ! -f "$LATINUM_TEST_HOME/ready" ]]; do kill -0 "$pid"; sleep 1; done
cp "$baseline/previous" "$LATINUM_TEST_HOME/private/previous"
KATRA_WASM="$LATINUM_TEST_HOME/private/katra.wasm" go test -race -count=1 -v ./cmd/ledger ./sdk/go/latinum
