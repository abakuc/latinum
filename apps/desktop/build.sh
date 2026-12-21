#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")" && pwd)
flags=()
# Avoid host-specific instruction selection across x86-64 CI machines.
if [[ $(uname -sm) == "Linux x86_64" ]]; then
  flags=(-target x86_64-linux-gnu -mcpu=baseline)
fi
"${ZIG:-zig}" build-exe "$root/main.zig" -lc -O ReleaseSmall "${flags[@]}" -femit-bin="${1:?launcher output required}"
