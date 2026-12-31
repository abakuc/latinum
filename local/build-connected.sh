#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
[[ "$(uname -sm)" == "Linux x86_64" ]] || exit 2
tools=${1:?tools directory}
mkdir -p "$tools"
tools=$(realpath "$tools")
bash comparison/build.sh
go build -trimpath -o "$tools/sandbox" ./cmd/sandbox
go build -trimpath -o "$tools/terminal" ./cmd/terminal
npm ci --prefix comparison --ignore-scripts --no-audit --no-fund
npm run --prefix comparison build
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --retry 3 -o "$tmp/tb.zip" https://github.com/tigerbeetle/tigerbeetle/releases/download/0.18.2/tigerbeetle-x86_64-linux.zip
echo "96b2ae5a306d6df8972b8c28b701d5384573c049c30d2e6d77641b8e33634aca  $tmp/tb.zip" | sha256sum -c -
unzip -p "$tmp/tb.zip" tigerbeetle > "$tmp/tigerbeetle"
install -m 0755 "$tmp/tigerbeetle" "$tools/tigerbeetle"
