#!/usr/bin/env bash
# Synthetic rehearsal only. Start from the repository root with a built domain-view binary.
set -euo pipefail
umask 077
binary=${1:?provide the domain-view executable}
package=${2:-escrow}
reader=alice
if [[ ${3:-} == journey ]]; then reader=bob; fi
case "$package" in
  escrow) pin=bfba76511d65d9766902cfc40b5d49ea3103866c31e346ceb91374f42f3146dc ;;
  marketplace) pin=2879e18dd334d876c601501f2ed436980435cfaf6d9da1623e039b9475773b20 ;;
  *) exit 2 ;;
esac
dir=$(mktemp -d)
pid=
cleanup() {
  if [[ -n $pid ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  rm -rf -- "$dir"
}
trap cleanup EXIT
mkdir "$dir/archive"
cp config.yml "$dir/directory.yaml"
digest() { sha256sum "$1" | awk '{print "sha256:"$1}'; }
# These example grant values have no authority beyond this disposable process.
jq -n --arg name "$package" --arg pin "sha256:$pin" --arg directory "$(digest "$dir/directory.yaml")" --argjson expiry "$(( $(date +%s)+300 ))" '
  {Workspace:"north/gbp7", Person:"owner", TokenDigest:"", DirectoryDigest:$directory, Expires:$expiry,
  Session:{
    Head:{Count:0,Digest:""},
    Grant:{Scope:{Tenant:"north",Ledger:101},Manage:true,Read:false,Propose:false,PackageAllows:true},
    Selection:{Scope:{Tenant:"north",Ledger:101},Name:$name,Version:"1.0.0",Digest:$pin,Generation:0},
    Objects:[],Edges:[]
  }}' > "$dir/control.json"
"$binary" install "$dir" "$(digest "$dir/control.json")" < "domains/$package/example.yaml" > "$dir/installed"
openssl rand -hex 24 | tr -d '\n' > "$dir/token"
jq --arg reader "$reader" --slurpfile installed "$dir/installed" --arg digest "$(digest "$dir/token")" '
  .Person=$reader|.TokenDigest=$digest|
  .Session.Head=$installed[0].Head|.Session.Selection=$installed[0].Selection|
  .Session.Grant.Manage=false|.Session.Grant.Read=true|.Session.Grant.Propose=true|
  .Session.Objects=[{Scope:.Session.Grant.Scope,ID:"sample"} +
    (if .Session.Selection.Name=="escrow" then {Kind:"deal",Fields:{reference:"hidden"}}
     else {Kind:"merchant",Fields:{}} end)]
' "$dir/control.json" > "$dir/reader"
mv "$dir/reader" "$dir/control.json"
"$binary" serve "$dir" "$(digest "$dir/control.json")" &
pid=$!
for _ in {1..100}; do [[ -S $dir/domain.sock ]] && break; sleep .05; done
printf 'Authorization: Bearer %s\n' "$(cat "$dir/token")" > "$dir/header"
read_view() {
  curl -fsS --noproxy '*' --max-time 5 --unix-socket "$dir/domain.sock" -H "@$dir/header" -H "Accept: $1" http://localhost/domain
}
if [[ ${3:-} == journey ]]; then
  read_view application/json | jq -e '.Nodes[0].ID=="sample" and (.Workflows|length)==0' >/dev/null
  export LATINUM_DOMAIN_DIR="$dir" LATINUM_TEST_PACKAGE="$package"
  node comparison/browser.cjs --connected
  node comparison/browser.cjs --connected --desktop
else
  read_view application/json | jq -e '.Nodes[0].ID=="sample" and (.Workflows|length)==4' >/dev/null
  read_view text/html | grep -q 'Account proposals'
  read_view text/plain
  if [[ ${CHECK_DOMAIN_CLIENTS:-} == 1 ]]; then
    LATINUM_DOMAIN_DIR="$dir" node --test comparison/installed.test.mjs
  fi
fi
