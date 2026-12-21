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
