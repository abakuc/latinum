# Read an installed customer package

This optional local comparison runs outside the ledger. The operator installs a
reviewed package into a private archive. A separate command serves one synthetic
principal over a Unix socket. There is no public listener, network client, bank
connector or financial writer. Keep this process under a dedicated local user.
The financial host still runs independently, with no package resolver.

From the repository root, with Go, jq, OpenSSL and curl installed, run the
disposable escrow example. It installs the pinned definition, uses a new random
credential and checks the HTML, JSON and text views. It removes the example on
exit. Its generated pins demonstrate the mechanics only.

```sh
go build -o /tmp/domain-view ./cmd/domain-view
bash cmd/domain-view/example.sh /tmp/domain-view
```

## Operator interface

Supply `domain-view install|remove|export|serve PRIVATE_DIR CONTROL_SHA256`.
Use a private 0700 directory with a 0700 archive subdirectory, a directory.yaml
validated by the existing approval directory parser, and a control.json file in
the exact field order shown in [the example](example.sh). The SHA-256 argument
starts with `sha256:` and covers the exact control bytes, including whitespace.
The operator must authenticate the current pin, principal, scope, directory,
expiry in Unix seconds, grant, archive head and visible objects independently.
Do not accept these from the package or a browser. Retain the current archive
head outside the archive. Serialise changes and stop the viewer before replacing
the control. Never treat stale files as current authority.

- Install consumes YAML on stdin. Supply a reviewed name, semantic version,
  digest and generation zero. Keep the returned Head and Selection separately.
  Remove consumes the current selection and returns a new Head. Export writes
  the retained original bytes for the selected binding. These local operations
  require a matching admin and explicit management grant. After an ambiguous
  write reconcile the retained revisions before retrying.
- Serve exposes only GET /domain on domain.sock. Send one Bearer token with
  32–64 characters matching TokenDigest. Requests recheck the pinned directory
  and control, workspace membership, exact ledger, expiry and package selection.
  A member requires both read grants. Workflow proposals also require operations
  membership and an explicit proposal grant. Keep credentials and original
  fields out of the URL. HTML for web and desktop, text/plain for a terminal
  and application/json for an explorer share one filtered view.

## Qualification boundary

The [installed helper](../../domains/installed) can check an uncommitted vote
against a fresh session and can compare a customer mapping with the exact typed
graph. The host must confirm the source ledger and serialize policy and package
changes at use. The helper cannot grant an approval or interpret a financial
result as a migration receipt. A missing graph blocks its business comparison.
Existing committed releases remain subject to the financial recovery rules.

Build the existing decision module with `bash comparison/build.sh` and run each
comparison separately. These use real Cedar and Wasm decisions on synthetic
states with simulated identity facts. No live passkey or custody is exercised.

```sh
export LATINUM_WASM="$PWD/comparison/decisions.wasm"
go test -race -count=1 ./cmd/domain-view -run '^TestInstalled(Host|Approval)$/^escrow$'
go test -race -count=1 ./cmd/domain-view -run '^TestInstalled(Host|Approval)$/^marketplace$'
```

Independent package reports, client integration outside this local host,
operator custody and dispatch qualification remain separate.
