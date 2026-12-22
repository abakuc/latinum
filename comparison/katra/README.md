# Katra identity and Cedar comparison

Run `make -C comparison/katra verify` with Go 1.27.4, rustup, Rust 1.85.1
and its wasm32-unknown-unknown target. The separate Go module pins public
Katra source. It builds the matching Wasm in a disposable directory and
imports Latinum's existing Cedar transfer policy from this checkout.

This test supplies synthetic verified facts and server-owned grants for
one isolated ledger. Cedar computes a conditional permission for the
proposed action. It assumes current identity and, for review, a successful
step-up. Those conditions are obligations. Katra must then validate the
actual snapshot and consume a valid confirmation before returning success.
A Cedar result by itself never authorises a request.

The cases cover a workload proposal, denied workload review, self-review,
wrong application and tenant, missing membership, expiry, revocation,
changed policy or terms, missing confirmation and a repeated proof.
The test-only store is sequential. The Katra tests cover concurrent
consumption separately. No live authentication, production grants,
financial instructions or changes to the headless server are involved.
