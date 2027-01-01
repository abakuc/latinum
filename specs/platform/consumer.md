# Disposable consumer comparison

The journal is now the one in [the scale design](../scale/README.md). It replaces
the slots and the limit in the next paragraph, which describe the earlier host.
The rest applies, with a queue for each tenant in place of one writer lock.

The single writer owns a dedicated synthetic cluster and immutable provider
journal. A tenant can claim 1024 instructions, including registrations.
Slot N requires a confirmed prefix of length N. A retry keeps every term.
A full prefix permits exact replay only. Each linked instruction is exactly
two same-ledger payments with distinct deterministic engine IDs in one
linked batch. Require both receipts and both full rows in order. Never
count one leg as success. A warm writer may remember positive immutable
reads. Reconciliation discards that memory, compares engine observations
and re-reads provider state. Statement offsets index one ledger's immutable
prefix. The first page fixes its upper bound.

The private identity bridge admits only fresh Dex logins verified by the
pinned local broker. It exchanges one login for a separate unguessable
session per allowed tenant. These are local synthetic capabilities. They
are never written to evidence. The service reads current session state and
policy on every request under the writer lock. Require issuer, audience,
subject, tenant, session, generation, active status and expiry to match.
Katra must accept the binding and Cedar must permit the requested action.
Never infer a tenant from a request. A reviewer cannot submit operations.

When policy requires approval, a trusted verifier supplies current proof
of independent review bound to the tenant, policy revision and canonical
instruction. A proof is single-use. Fail closed if the verifier is absent.
Debit limits count payments and reservations at admission, including both
linked legs. Posting or voiding does not increase the admitted amount.
A time uncertainty or incomplete journal cannot enable a new debit.
A receipt conflict, mismatched evidence and unknown outcome stay distinct.

Compare registration, issuance, linked payments, hold and resolution,
statement pages, exact replay and reconciliation through the public client.
Run with all three local profiles. A changed or missing identity, policy,
store, engine or broker must prevent readiness. Check teardown by ownership.
This extends the implementation comparisons of submission, isolation,
authority and registration. It adds no independent proof or release claim.
