#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")" && pwd)
test "$(uname -sm)" = 'Linux x86_64'
test "$("$ZIG" version)" = 0.17.1
bash "$root/build.sh" "$1"
echo "cedc0f22df61e02293c78813547204aaaae720027a943cb329462e68a6264a41  $1" | sha256sum -c -
