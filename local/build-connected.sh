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
curl -fsSL --retry 3 -o "$tmp/tb.zip" https://github.com/tigerbeetle/tigerbeetle/releases/download/0.18.1/tigerbeetle-x86_64-linux.zip
echo "9e8f2cd6e0e4b80a846caf73ec3e881cc3dae92f1196e136caab358124d29a49  $tmp/tb.zip" | sha256sum -c -
unzip -p "$tmp/tb.zip" tigerbeetle > "$tmp/tigerbeetle"
install -m 0755 "$tmp/tigerbeetle" "$tools/tigerbeetle"
