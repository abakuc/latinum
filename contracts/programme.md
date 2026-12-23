# Transfer programme · issue 31

Owners are Latinum for the connected service and Holodeck for independent observation. Use the existing local-only authority profile and the pinned Allium 3.0.3 / Bend 2.0.37 gate. No release or live endpoints.

## M1

1. Register currency ledgers from the operator directory. One immutable numeric ledger per tenant and currency. Preserve every existing mapping. Additions start at zero with an explicit funding posting. Never migrate balances by renaming a ledger.
2. Use scoped colon-separated account addresses with stable account IDs, accounting type and normal side. Refuse unknown, duplicate, cross-ledger and identical endpoints. An administrator controls the chart.
3. Each transfer has one scoped ID, reference, metadata and ordered postings in whole scale-seven units. Sum with checked arithmetic and enforce the existing rolling limits and Cedar grants. Reject unsupported precision.
4. Use stable leg IDs and one linked TigerBeetle batch for a split. Persist uncertainty before send. Look up all legs before retry. A partial match or different immutable field stops reconciliation.
5. Admit a closed set of templates for payment, split, refund and reversal. Refuse arbitrary scripts, force and cross-currency moves. Keep the existing simple reservation and capture route compatible.
6. Preview has no side effects. Bind approval to exact template revision, scope, postings, metadata and reference. Revalidate at submission, vote and recovery. A changed plan needs new approval.
7. Compensate by reversing original posting directions and referencing the released original. A reversal covers the entire remainder. Bound cumulative refunds by what the original credited to each account, not per leg. Serialise competing approvals and never delete history.
8. Use the transfer ID as the scoped retry key. An identical retry returns its existing effect. Changed content conflicts. Enforce reference uniqueness and bound metadata.
9. Read account statements and a trial balance from a single reconciled scope revision. Show funding, both sides of every posting and separate debit and credit totals. Require equality with TigerBeetle. Never authorise using reports.

## M2

1. Consume real RabbitMQ change events. Validate scoped transfer identity, both accounts and amount against the ledger. Acknowledge after durable handling. Redelivery must have one effect.
2. Exercise the shared plan with DynamoDB, Durable Objects and Firestore in the existing disposable provider profiles. Check conditional writes, readback, audit, recovery, rejection and cleanup. Keep external endpoints disabled.
3. Separate candidate comparisons from operator observation. Require an independently controlled observer, protected evaluation and admission for qualification. Absence of any is unknown. Neither a passing test nor a self-produced receipt establishes independence.
4. Present approval, posting identities, snapshot and observation status by transfer. Retain run, source and evidence bindings. Explicitly distinguish local evidence from qualification.

## Controls

The plan model abstracts correct classification of valid programs, exact approvals and atomic engine matches. The projection model abstracts observed delivery, conditional commit and acknowledgement. Each control removes a positive guard. The initial state is fresh. Exercise negative guards with unchanged state and replay the successful path. Integer arithmetic, physical isolation, crash recovery, policy and provider behavior require separate comparisons. These finite proofs establish no live financial or operating claim.
