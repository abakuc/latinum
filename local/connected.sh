#!/usr/bin/env bash
set -euo pipefail
umask 077
if [[ $# -gt 0 ]]; then set -- "$(realpath -m "$1")"; fi
cd "$(dirname "$0")/.."
home=${1:-"$HOME/.latinum-sandbox"}
mkdir -p "$home"
home=$(realpath "$home")
[[ $(stat -c %u:%a "$home") == "$(id -u):700" ]] || { echo 'Use a private directory with mode 0700' >&2; exit 2; }
if [[ ! -f "$home/.connected" ]]; then
  [[ -z $(ls -A "$home") ]] || { echo 'Start with a new directory' >&2; exit 2; }
  echo protected > "$home/.connected"
fi
# The engine cannot protect accounts that already exist, so an older sandbox
# would accept no new transfer. Never change or remove it here.
if [[ $(cat "$home/.connected") != protected ]]; then
  echo "$home was made before every account was kept out of minus. Move it away or give a new directory. See local/connected.md." >&2
  exit 2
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
  if curl --noproxy "*" -fsS -H "Host: localhost:8791" http://127.0.0.1:8791/workspaces >/dev/null 2>&1; then break; fi
  sleep .1
done
kill -0 "${pids[0]}"
printf "Invitations   %s/invitations.json\n" "$home"
"$tools/sandbox" "$home" "$tools/tigerbeetle" comparison/decisions.wasm &
pids+=("$!")
if [[ ${LATINUM_DESKTOP:-} == 1 ]]; then
  bash apps/desktop/window.sh "${LATINUM_WINDOW_NAME:-default}" &
  pids+=("$!")
fi
wait -n
