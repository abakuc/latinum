#!/usr/bin/env bash
# Tool retrieval only. Caller extracts Zig only after both checks pass.
set -euo pipefail
cd "${RUNNER_TEMP:?}"
# Ubuntu noble universe/binary-amd64, verified against its signed Release.
curl --proto '=https' -fsSL --connect-timeout 5 --max-time 15 --retry 1 --max-filesize 65536 \
  https://archive.ubuntu.com/ubuntu/pool/universe/m/minisign/minisign_0.11-1_amd64.deb -o minisign.deb
echo '854c5f9dddaa99a02915f8cacd41e03442cb6cda25f7bbc53c0a3d297bcd064f  minisign.deb' | sha256sum -c -
dpkg-deb -x minisign.deb verifier

# https://ziglang.org/download/ and https://ziglang.org/download/community-mirrors/
archive=zig-x86_64-linux-0.17.1.tar.xz
digest=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a
key=RWSGOq2NVecA2UPNdBUZykf1CCb147pkmdtYxgb3Ti+JO/wCYvhbAb/U
for base in https://pkg.hexops.org/zig https://zig.linus.dev/zig https://ziglang.org/download/0.17.1; do
  echo "Checking $base"
  if curl --proto '=https' -fsSL --connect-timeout 5 --max-time 45 --max-filesize 57411036 "$base/$archive" -o "$RUNNER_TEMP/zig.tar.xz" &&
    echo "$digest  $RUNNER_TEMP/zig.tar.xz" | sha256sum -c - &&
    curl --proto '=https' -fsSL --connect-timeout 5 --max-time 10 --max-filesize 4096 "$base/$archive.minisig" -o "$RUNNER_TEMP/zig.tar.xz.minisig" &&
    "$RUNNER_TEMP/verifier/usr/bin/minisign" -Vm "$RUNNER_TEMP/zig.tar.xz" -P "$key"; then
    exit 0
  fi
done
exit 1
