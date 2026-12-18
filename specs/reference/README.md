# Ledger reference obligations

Use the [page index](index.md) for the 0.18.1 source baseline, the [result inventory](../../conformance/statuses.json) for all 27 account and 68 transfer statuses in the Go client and the [transition cases](../../conformance/reference.json) for the 16 finite projections. The existing three component entries remain mandatory in the protected profile. The lesson manifest is separate.

## What must be compared

* Check all six account bits and nine transfer bits, including mutually exclusive constraints, linked chains, pending, post, void, balancing, closing and historical imports. Compare the two direction flags and reversed order for account history and the reverse query flag. Treat reserved bits as invalid.
* Test all eight operations on isolated data. Check order, metadata intersections, cursor exclusions, invalid filters, missing IDs, inclusive timestamp bounds and the transfer associated with each historical balance. Never assume a snapshot across pages. Check result positions as well as status values.
* Fresh imported accounts and transfers use monotonic historical timestamps. Check mixed batches in both directions, collisions, future timestamps, account precedence and forbidden timeouts. Test closure on either side, opposite-side traffic, refused posting while closed, void/reopen, closed creation and full settlement of an ordinary pending transfer.
* Challenge a linked group next to an independent request. Verify balances, transfer absence and independent success. Exercise an explicit multi-debit split and an FX trade selling 101 units for 151 under a 3/2 floor quote plus a separate fee of 2. Fail the liquidity leg after both source legs and require complete rollback. The example price is a client assumption.
* For a payment of 73, return 13, reject 61, then return 60. Bind the return to the original transfer, reverse the account direction, preserve the original and use a linked, separately funded allowance. Retry the same return ID and challenge an unrelated reference. This is a synthetic application policy. TigerBeetle has no general refund authorisation service.
* Compare every supported result code with its SDK value. Drive the reachable validation failures on a real disposable engine. Keep any clock-dependent exception explicit. The historical amount_must_not_be_zero is obsolete for this client. Test zero as a valid transfer. Avoid interpreting an unchanged balance as proof that no transfer exists.
* Exercise retention of a failed transfer ID, lost-reply recovery and cross-session lookup. Client queueing, eviction and consensus are separate from the session projection.

## Proof boundary

Each transition case specifies the source stage, required evidence and destination. Compare every valuation, including single-guard refusals preserving state, against the independent interpreter. The [component manifest](../../proofs/local-verification-manifest.json) binds every source, initial state and required guard removal. The projected flags are assumptions. The model cannot establish that a parser, server, clock or caller supplied true facts.

[Reference.lean](../../proofs/Reference.lean) proves conditional arithmetic, cursor, flag and atomic publication properties. The rollback model assumes one publish decision for every leg. The return cap assumes an authentic principal, an accurate cumulative total and a serialised update. The checked identities do not establish FX price fairness, legal entitlement, actual atomicity or implementation refinement. Application policies here are additional constraints for the examples. Upstream permits other choices.
