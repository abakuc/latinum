# Offline customer catalogue

Parse accepts a single bounded YAML document using the versioned
[escrow](../escrow/example.yaml) and [marketplace](../marketplace/example.yaml)
shapes. Supported fields are strings with optional required presence.
Cardinality constrains the maximum number of edges on either side of a
typed relationship. Nodes may be isolated. Names are identifiers, never
commands or paths. Treat field values as untrusted display text.

The operator supplies a confirmed scope, reviewed binding and current policy
decisions. A Registry retains exact bytes per scope, name and version in
memory. Replacing or removing a selection invalidates proposals for that
generation. Export checks scope and retained digest. Project intersects the
two caller-provided decisions and checks the entire graph before returning
account template proposals. No account creation, posting, tenant membership
change or authorisation follows from a graph. No package is loaded by default.

Run `go test -race ./domains/catalogue`. These are implementation comparisons.
The in-memory Registry has process lifetime. Never persist its generation as an approval.
Host authentication and final financial authorisation remain separate.

## Local archive and views

Archive persists at most 128 changes in a trusted local directory with mode
0700 and hard-link support. Start with an empty Head. The host must retain
the returned count and digest separately and serialise changes with its own
policy decisions. A new change includes the previous head. Opening a stale
head, losing an entry or changing its bytes blocks projection. An ambiguous
write needs operator review against the expected change. Never reconstruct
trust from an untrusted directory. Removal retains the original bytes for
authorised recovery. A missing resolver cannot change the financial journal.

Mount Archive.Handler under GET /domain behind the host's session resolver.
The resolver provides fresh permissions, the current selection and only
objects visible to that principal. The HTML view is shared by web and
desktop. Request text/plain for terminal output or application/json for
the graph. Neither the caller nor the package supplies a tenant override.
A workflow is an account proposal only. Check Current on the exact selection
and instruction again before consuming a vote. This check alone cannot
release a transfer. The service is opt-in and remains outside cmd/ledger.

Run the two reference comparisons separately with
`go test ./domains/catalogue -run '^TestInstalledReferences$/^escrow$'`
and `go test ./domains/catalogue -run '^TestInstalledReferences$/^marketplace$'`.
Separate test runs do not establish independent reviewer custody.

[Exercise the optional installed host](../../cmd/domain-view/README.md) with an
operator-pinned directory, filtered synthetic grant and read-only Unix socket.
