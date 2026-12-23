#!/usr/bin/env bash
# Worker only. Credentials and browser traffic stay on the host.
set -euo pipefail
home=$(realpath -e "$1")
# The control plane is queue.db, or on postgres the schema the gateway created.
if [[ "$PROFILE" == postgres ]]; then control="$home/control-schema"; else control="$home/queue.db"; fi
[[ $(stat -c %u:%a "$home") == "$(id -u):700" && -f "$control" ]]
[[ "$LATINUM_BROKER" =~ ^[a-f0-9]{64}$ && "$COMPOSE_PROJECT_NAME" =~ ^latinum-[a-z]+-[a-z0-9]+$ ]]
name="$COMPOSE_PROJECT_NAME-sender"
exec docker run --rm --pull=never --name "$name" --network "container:$LATINUM_BROKER" \
  --label "latinum.project=$COMPOSE_PROJECT_NAME" --cap-drop=ALL --security-opt seccomp=unconfined \
  --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp \
  --mount "type=bind,src=$home,dst=/lab" -e "LATINUM_PROFILE=$PROFILE" \
  "$COMPOSE_PROJECT_NAME-fixture" /app/sandbox /lab /app/tigerbeetle /app/decisions.wasm
