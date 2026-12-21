# Synthetic migration comparison

This Go package compares a normalised, already ordered snapshot with
observed rows. It does not connect to a source or import records. The input
owner must supply the expected count and complete history independently.
Snapshot has no opening amount. Use whole unsigned strings at scale seven.
Each account retains its source ID and asset. Financial maps each exact
source reference to one destination ID. A linked flag connects an event
to its immediate successor. Full post and void events identify a previous
reservation and repeat its exact terms. Other semantics require separate
mappings and comparisons.

Freeze the three Pin values before comparison. They hash the Go JSON encoding
of each typed value separately. A missing business mapping is explicitly
omitted. Compare validates the snapshot and financial mapping before reading
business definitions. It reconstructs posted and pending sides and compares
every event in sequence. The optional mapping carries customer labels,
account bindings and directed edges. Unbound accounts are reported. Missing
observations remain unknown. Invalid input blocks the affected comparison.
Cancellation requires a fresh replay of the same frozen packet.

Run `go test -race ./migration`. The fixtures include two graph interpretations
of the same financial rows. They establish local comparison behaviour only.
No customer hierarchy or business code runs during financial replay.
Adapters must reject unknown fields, preserve the original source bytes,
validate domain-specific cardinalities and verify custody independently.
The caller can manufacture observed values. Never promote these results
to receipts, attestations or import permission.

## Durable replay of a synthetic export

The [replay command](../cmd/replay) accepts the standard Go JSON encoding
of Input, including explicit arrays for Accounts and Events, an account map
and an explicit null Business when omitted. Freeze Pin values independently.
The operator provides a local directory with mode 0700 on a filesystem
supporting hard links and directory sync. Use a private, trusted path.

```sh
go run ./cmd/replay "$dir" "$tenant" "$source" "$financial" "$business" < export.json
```

The source claim binds tenant and export ID to the exact snapshot. Each set
of mapping pins produces one immutable result. Only a fully checked JSON
result is consumable. A source claim alone carries no verdict. Retry unchanged
after interruption. If a process is killed, hidden staging files can remain.
With all writers stopped the operator may remove abandoned .stage-* files.
Corrupted claims or results block replay and require investigation. These
outputs are proposals for external comparison. They are never ledger entries
or independent receipts. Live source adapters and financial import are excluded.

## Synthetic Formance posting fixture

The [adapter](../cmd/formance) accepts only the [synthetic profile](testdata/formance.json).
It is not a client for a live Formance API. Run from the repository root.

```sh
dir=$(mktemp -d)
go run ./cmd/formance "$dir" ferenginar sha256:c362e9075af1ae3485a9341214479108e003c555053a1c241dd9784c42f07084 3 < migration/testdata/formance.json > "$dir/proposal.json"
go test -race ./migration -run '^TestFormanceProfile$'
```

Use the exact field names and order shown. The operator supplies an independent
byte digest, tenant and expected posting count. The adapter preserves input
bytes under an immutable tenant/export key in the private staging directory.
A changed file under that identity conflicts even if only whitespace changed.
Keep that file, the original digest and the separately reviewed replay pins
together. A retained input is not a successful replay. Review the proposal
before supplying it to the replay command. The host owns cleanup after review.

The profile represents ordered posted batches. Each posting debits the source
and credits the destination. Event IDs join the original unsigned batch ID and
one-based posting index with a colon. Only the final posting of a batch ends
its linked group. Account addresses remain opaque and unchanged, including
colons. Each must have exactly one denomination. ASCII uppercase asset codes
carry an explicit precision from 0 through 38. Positive whole-unit strings
convert exactly to scale seven within the unsigned 128-bit limit. Unsupported
fields, pending or reversed batches, multiple scales for the same code,
duplicate identifiers, missing accounts and inexact conversions fail closed.
The adapter does not infer business meaning or create a ledger entry.
