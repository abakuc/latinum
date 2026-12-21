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

## Connected clients

For a disposable sandbox, keep the example host running and set
`LATINUM_DOMAIN_DIR` to its absolute private directory when starting
`./latinum` or `./latinum --desktop`. The directory must be operator-owned
with mode 0700 and contain the host socket and a private `token` file
(48 lowercase hex digits, no newline, mode 0600). Use the same config.yml
bytes on both sides. Never put the token in a URL or browser storage.
For a self-contained test use `CHECK_DOMAIN_CLIENTS=1` with the example
command above after installing the comparison dependencies.

On a successful ledger read the local gateway requests the current
text projection over the private socket. The host binds the result to its
directory digest, workspace and reader. The gateway checks that binding
against the signed-in principal and rechecks the session after the read.
The optional panel below the shared workspace and the paired terminal show
the same read-only snapshot of labels, counts, entity links and proposals.
A proposal cannot be submitted from this view. Login, scope and financial
state still come from the existing sandbox. Pairing remains one-use.

Absent, denied, unsupported, expired or oversized projections are omitted.
An absent panel says nothing about financial history or the number of
business objects. The operator manages the trusted files and local process.
This example grants no enterprise identity or independent qualification.

### Signed-in client comparison

The Tenant console workflow runs an isolated job for each reference package.
Each job starts a private socket, grants a single reviewer read access and runs
the same connected transfer checks twice. The first run uses a web browser.
The second launches the Linux desktop executable with a disposable Chromium
profile. Both use virtual WebAuthn authenticators and the compiled terminal.

To reproduce a job from the repository root, use the connected tools and
browser dependencies from [the workflow](../../.github/workflows/approval.yml).
Set `LATINUM_TOOLS` to the connected tools directory, `LATINUM_TEST_DESKTOP`
to the absolute launcher path, `NODE_PATH` to the Playwright modules and
`CHROME_BIN` to Chrome. Use a private temporary filesystem with enough space
for a TigerBeetle development replica.

```sh
go build -trimpath -o "$LATINUM_TOOLS/domain-view" ./cmd/domain-view
bash cmd/domain-view/example.sh "$LATINUM_TOOLS/domain-view" escrow journey
bash cmd/domain-view/example.sh "$LATINUM_TOOLS/domain-view" marketplace journey
```

The reviewer sees only counts and synthetic identifiers. The test checks
the expected text against the authenticated API, the rendered workspace
and a paired terminal before and after restarting the ledger worker. A
second reader on the same ledger and a reviewer on another ledger retain financial access without the package. Reused pairing codes
fail and logging out removes the panel. Evidence contains input digests,
the revision and comparison summaries. This checks the integrated clients
under simulated identities. It does not establish independent operator
custody, hardware passkey support or production financial qualification.
