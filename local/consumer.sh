# Sourced from run.sh after endpoint validation and image preparation.
# The caller creates an empty private directory and owns only this process.
control=$(realpath -e "${3:?private launch directory}")
[[ "$control" == /tmp/* && "$control" != *,* && -O "$control" && $(stat -c %a "$control") == 700 ]]
[[ -z $(ls -A "$control") && "$PROFILE" != postgres ]]
count=${4:-1}
[[ "$count" =~ ^([1-9]|[1-5][0-9]|6[0-4])$ ]]
echo "Private directory and scope count validated"
umask 077
mkdir "$control/private"
home="$control/private"
echo "Preparing pinned Katra and service"
go mod download github.com/abakuc/katra
src=$(go list -m -f '{{.Dir}}' github.com/abakuc/katra)
[[ -n "$src" ]] || { echo "Missing Katra module"; exit 1; }
cargo +1.85.1 build --locked --release --target wasm32-unknown-unknown --manifest-path "$src/Cargo.toml" --target-dir "$work/target"
cp "$work/target/wasm32-unknown-unknown/release/katra.wasm" "$home/"
go build -trimpath -o "$home/api" ./cmd/ledger
sha256sum "$home"/{api,katra.wasm} "$work/tigerbeetle"
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -x509 -days 1 \
 -subj /CN=localhost -addext subjectAltName=DNS:localhost -keyout "$home/key.pem" -out "$home/cert.pem"
services=(store)
if [[ "$PROFILE" != cloudflare ]]; then services+=("$PROFILE"); fi
compose up -d --no-build --pull missing "${services[@]}"
broker=$(compose ps -q broker)
[[ -n "$broker" ]]
wait_store() {
for i in {1..100}; do
 if compose exec -T store node -e 'fetch("http://127.0.0.1:8888/ready").then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))'; then break; fi
 sleep 1
done
compose exec -T store node -e 'fetch("http://127.0.0.1:8888/ready").then(r=>process.exit(r.ok?0:1))'
}
wait_store
compose logs --no-color store 2>&1 | grep -o "PROBE .*" || true
worker=(docker run --rm --pull=never --network "container:$broker" --label "latinum.project=$COMPOSE_PROJECT_NAME"
 --cap-drop=ALL --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp)
image="$COMPOSE_PROJECT_NAME-fixture"
ledger=$("${worker[@]}" -d --security-opt seccomp=unconfined "$image" sh -ec '
 ./tigerbeetle format --cluster=7001 --replica=0 --replica-count=1 --development /tmp/consumer.tigerbeetle
 exec ./tigerbeetle start --addresses=127.0.0.1:3001 --development /tmp/consumer.tigerbeetle')
worker+=(--mount "type=bind,src=$home,dst=/private")
login() { "${worker[@]}" "$image" node consumer-login.mjs "$count"; }
start_api() {
 rm -f "$home/api.sock"
 api=$("${worker[@]}" -d -e PROFILE="$PROFILE" "$image" /private/api --consumer /private)
 for i in {1..100}; do
   if [[ -S "$home/api.sock" ]]; then (docker logs -f "$api" 2>&1 | grep --line-buffered "^LAP" || true) & return; fi
   sleep .1
 done
 docker logs "$api" >&2
 return 1
}
login
start_api
touch "$control/ready"
last=$SECONDS
while [[ ! -f "$control/stop" ]]; do
 if [[ -f "$control/restart" ]]; then
   docker stop -t 5 "$api" >/dev/null
   if [[ -f "$control/restart-store" ]]; then
     compose restart -t 5 store
     wait_store
     rm "$control/restart-store"
   fi
   start_api
   rm "$control/restart"
 fi
 if (( SECONDS-last > 32 )); then login; last=$SECONDS; fi
 [[ $(docker inspect -f '{{.State.Running}}' "$ledger") == true && $(docker inspect -f '{{.State.Running}}' "$api") == true ]]
 sleep 1
done
