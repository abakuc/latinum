#!/usr/bin/env bash
# Own one disposable browser lab per checkout. Its normal EXIT trap alone
# owns Docker cleanup. Never recover a daemon by signalling a saved PID.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOFLAGS=-p=2 GOWORK=off
unset GITHUB_OUTPUT
fail() { echo "$*" >&2; exit 1; }
step=${1:?expected preview action}
case "$step" in
  dist)
    revision=$(git rev-parse HEAD)
    mkdir -p dist
    archive="dist/latinum-$revision.tar.gz"
    git archive --prefix=latinum/ --add-virtual-file="latinum/REVISION:$revision" "$revision" |
      gzip -n > "$archive.tmp"
    mv "$archive.tmp" "$archive"
    (cd dist; sha256sum "${archive#dist/}" > SHA256SUMS)
    echo "$archive"
    exit 0 ;;
  up|demo|verify|chaos|evidence|down) ;;
  *) fail 'unknown preview action' ;;
esac

profile=${PROVIDER:-aws}
case "$profile" in aws|cloudflare|gcp|postgres) ;; *) fail 'Expected aws, cloudflare, gcp or postgres' ;; esac
base=$PWD/.latinum-preview
mkdir -m 700 -p "$base"
[[ ! -L "$base" && $(stat -c %u:%a "$base") == "$(id -u):700" ]] || fail 'Use a private preview directory'
exec 9>"$base/lock"
flock -n 9 || fail 'Another preview operation is running'
active=$base/current
revision() {
  if [[ -f REVISION ]]; then cat REVISION; else git rev-parse HEAD; fi
}
healthy() {
  [[ ! -e "$run/exit" && ! -e "$run/stop" ]] &&
    grep -qx 'sandbox ready' "$run/up.log" &&
    curl --noproxy '*' --max-time 3 -fsS -H 'Host: localhost:8791' http://127.0.0.1:8791/workspaces >/dev/null 2>&1
}
down() {
  touch "$run/stop"
  for i in {1..120}; do
    if [[ -s "$run/exit" ]]; then
      [[ $(cat "$run/exit") == 0 ]] && grep -qxE 'Cleaned latinum-[a-z]+-[a-z0-9]+' "$run/up.log" ||
        fail "Preview stopped abnormally. Inspect $run/up.log before removing $active"
      rm "$active"
      echo "Stopped preview. Local records retained in $run"
      return
    fi
    sleep 1
  done
  fail "Cleanup unconfirmed. Inspect $run/up.log"
}
if [[ "$step" == up ]]; then
  [[ ! -e "$active" ]] || fail 'Preview already exists. Run make down first.'
  [[ -z ${LATINUM_CONFIG:-} ]] || fail 'Preview requires the repository fixture'
  rev=$(revision)
  [[ "$rev" =~ ^[0-9a-f]{40}$ ]] || fail 'Missing source revision'
  run=$(mktemp -d "$base/lab.XXXXXXXX")
  printf '%s\n' "$profile" > "$run/provider"
  printf '%s\n' "$rev" > "$run/revision"
  basename "$run" > "$active"
  nohup setsid bash -c '
    result=0
    bash local/run.sh "$1" --preview "$2" || result=$?
    echo "$result" > "$2/exit"
  ' preview "$profile" "$run" 9>&- </dev/null >"$run/up.log" 2>&1 &
  trap 'touch "$run/stop"; exit 1' INT TERM
  echo "Preparing $profile lab. Log $run/up.log"
  for i in {1..900}; do
    if healthy; then
      echo "Ready at http://localhost:8791"
      grep '^Invitations ' "$run/up.log"
      exit 0
    fi
    if [[ -s "$run/exit" ]]; then
      rm "$active"
      fail "Startup failed. Inspect $run/up.log"
    fi
    sleep 1
  done
  touch "$run/stop"
  fail "Startup timed out. Run make down and inspect $run/up.log"
fi

if [[ ! -f "$active" && "$step" == down ]]; then exit 0; fi
[[ -f "$active" ]] || fail 'Run make up first'
id=$(cat "$active")
[[ "$id" =~ ^lab\.[a-zA-Z0-9]{8}$ ]] || fail 'Invalid preview directory'
run=$base/$id
[[ -d "$run" && ! -L "$run" ]] || fail 'Missing preview directory'
if [[ "$step" == down ]]; then down; exit 0; fi
profile=$(cat "$run/provider")
[[ -z ${PROVIDER:-} || "$PROVIDER" == "$profile" ]] || fail "Active provider is $profile"
[[ "$(revision)" == "$(cat "$run/revision")" ]] || fail 'Revision changed. Start a new preview.'
healthy || fail 'Preview unavailable'
if [[ "$step" == evidence ]]; then
    for stage in demo verify chaos; do [[ -s "$run/$stage.sha256" ]] || fail "Run make $stage first"; done
    (cd "$run"; sha256sum -c {demo,verify,chaos}.sha256)
    mkdir -p "$run/evidence"
    (
      cd "$run"
      cp revision provider *.sha256 evidence/
      grep -E '^(--- PASS: TestConnected |Cleaned latinum-)' demo.log > evidence/demo.txt
      grep -E '^(ok[[:space:]]|Refused )' verify.log > evidence/verify.txt
      grep -E 'redelivery reconciled, balances 7500 and 2500|^Cleaned latinum-' chaos.log > evidence/chaos.txt
      cd evidence
      sha256sum revision provider *.sha256 *.txt > SHA256SUMS
      sha256sum -c SHA256SUMS
    )
    echo "Local comparison evidence $run/evidence"
    exit 0
fi
rm -f "$run/$step.sha256"
echo "Running $step for $profile. Log $run/$step.log"
(
case "$step" in
  demo)
    bash local/run.sh "$profile" --neutral
    ;;
  verify)
    bash local/refusal-test.sh
    LATINUM_WASM="$PWD/core/target/wasm32-unknown-unknown/release/latinum_decisions.wasm" go test -count=1 ./cmd/ledger ./cmd/demo ./internal/cdc
    ;;
  chaos)
    bash local/run.sh "$profile"
    ;;
esac
) > "$run/$step.log" 2>&1
healthy || fail "Lost sandbox during $step"
case "$step" in
  demo)
    grep -E '^--- PASS: TestConnected ' "$run/demo.log"
    grep '^Cleaned latinum-' "$run/demo.log"
    ;;
  verify)
    grep '^ok' "$run/verify.log"
    ;;
  chaos)
    grep -F 'redelivery reconciled, balances 7500 and 2500' "$run/chaos.log"
    grep '^Cleaned latinum-' "$run/chaos.log"
    ;;
esac
(cd "$run"; sha256sum "$step.log" > "$step.sha256")
