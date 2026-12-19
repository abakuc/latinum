#!/usr/bin/env bash
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
home=${1:-"$HOME/.latinum-sandbox"}
mkdir -p "$home"
home=$(realpath "$home")
[[ $(stat -c %u:%a "$home") == "$(id -u):700" ]] || { echo 'Use a private directory with mode 0700' >&2; exit 2; }
if [[ ! -f "$home/.connected" ]]; then
  [[ -z $(ls -A "$home") ]] || { echo 'Start with a new directory' >&2; exit 2; }
  touch "$home/.connected"
fi
exec 9>"$home/lock"
flock -n 9 || exit 2
tools="$home/bin"
bash local/build-connected.sh "$tools"
pids=()
cleanup() {
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
  wait || true
}
trap cleanup EXIT
node comparison/server.mjs "$home" --connected &
pids+=("$!")
for i in {1..100}; do
  kill -0 "${pids[0]}"
  [[ -e "$home/queue.db" ]] && break
  sleep .1
done
"$tools/sandbox" "$home" "$tools/tigerbeetle" comparison/decisions.wasm &
pids+=("$!")
wait -n
