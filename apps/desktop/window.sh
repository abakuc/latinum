#!/usr/bin/env bash
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/../.." && pwd)
profile=${1:-default}
[[ $profile =~ ^[a-zA-Z0-9_-]{1,40}$ ]] || { echo "Choose a short profile name" >&2; exit 2; }
home=${XDG_DATA_HOME:-$HOME/.local/share}/latinum
export LATINUM_DESKTOP_PROFILE="$home/profiles/$profile"
mkdir -p "$LATINUM_DESKTOP_PROFILE"
for dir in "$home" "$home/profiles" "$LATINUM_DESKTOP_PROFILE"; do
  [[ ! -L $dir && $(stat -c %u:%a "$dir") == "$(id -u):700" ]] || { echo "Use private desktop directories" >&2; exit 2; }
done
if [[ $root/apps/desktop/build.sh -nt $home/latinum-desktop || ! -x $home/latinum-desktop || $root/apps/desktop/main.zig -nt $home/latinum-desktop ]]; then
  bash "$root/apps/desktop/build.sh" "$home/latinum-desktop"
fi
exec "$home/latinum-desktop"
