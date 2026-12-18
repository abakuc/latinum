# Compare the lesson contracts

See the [numbered cases](../../specs/tigerlings/README.md). Each hosted run starts a fresh, disposable single replica. The numbered checks run in order. Some lessons build on earlier fixtures, including account history for 012–016. The first failure stops the sequence. The workflow requires a pass for each ID from 000 through 033 and checks container removal.

Run `go test ./conformance/lessons` to check the exercise inventory. This skips the live comparisons. Use the Lesson comparisons workflow on a disposable hosted runner for those. Its container uses loopback only and two read-only binary mounts and one read-only result inventory. The seccomp exception permits io_uring. Never point this suite at an existing cluster.

The archive checksum and version check belong to the harness. The client checks the configured cluster before connecting, maps currencies and codes, separates batch types, converts decimals and matches correction references. These refusals do not imply server enforcement. The SDK enforces request size. The other ledger checks use server results, reads and balances. The timeout cases poll pending amounts with a bounded wait.

These original synthetic scenarios sample the specified behaviour. They do not run the tutorial scripts, establish model refinement, test a production deployment or qualify a release.

## Reference comparisons

The reference suite runs after startup and before ordinary lesson writes. It starts with historical imports on the empty replica, then sends all 64 account and 512 transfer masks. Each linked mask has a terminal sibling and each closing mask has fresh counterparties. The comparison computes mode compatibility separately from the SDK bit codec. A tested mask covers one combination of non-flag fields. It cannot establish every validation precedence or every batch ordering.

The [status inventory](../statuses.json) maps the create result names to the pinned SDK values. Require 27 account and 68 transfer mappings. The hosted suite counts a status only after comparing the response row in position. Expect 94 distinct statuses on this clock. A current timestamp plus the largest 32-bit seconds duration cannot reach the signed 63-bit time boundary. For overflows_timeout check a real maximum-duration reservation and the [Lean arithmetic boundary](../../proofs/Reference.lean). No clock manipulation or observed server overflow is claimed.

The FX and refund examples implement the [selected policy](../../specs/reference/README.md) in synthetic tests. The first return's linked retry yields an existing row and a linked failure. Read back both legs and compare every field before interpreting this as a replay. A return allowance is funded once per synthetic sale. This is not a customer refund service.
