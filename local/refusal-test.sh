#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cat > "$work/sentinel" <<'PROBE'
#!/bin/sh
echo called >> "$MARKER"
exit 99
PROBE
chmod +x "$work/sentinel"
for bin in docker unzip curl go cargo; do ln -s sentinel "$work/$bin"; done
refuse() {
  local status=0
  env -i "PATH=$work:/usr/bin:/bin" "MARKER=$work/called" "$2" bash local/run.sh "$1" >"$work/output" 2>&1 || status=$?
  if [[ $status != 2 || -e "$work/called" ]]; then
    echo "Unexpected launcher activity for ${2%%=*}" >&2
    exit 1
  fi
}
refuse unsupported PROFILE=aws
for name in LATINUM_ENDPOINT LATINUM_STORE_URL TIGERBEETLE_ADDRESS AMQP_URL RABBITMQ_URL AWS_ENDPOINT_URL AWS_ENDPOINT_URL_DYNAMODB FIRESTORE_EMULATOR_HOST CLOUDFLARE_API_BASE_URL PGHOST DATABASE_URL DOCKER_HOST DOCKER_CONTEXT BUILDX_BUILDER BUILDKIT_HOST; do
  refuse aws "$name=https://outside.invalid"
done
echo 'Refused 16 invalid configurations before build, download or Docker'
