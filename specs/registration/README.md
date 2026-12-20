# Ledger and account registration · M4 proposal

This contract extends [the transfer programme](../../contracts/programme.md) for [#49](https://github.com/abakuc/latinum/issues/49). It describes one registration key. It does not change any frozen M3 input. The only financial effects come from transfers. Registration accepts no balance, posted or pending amount, or funding instruction.

## Inputs and authority

A ledger request identifies its tenant, canonical currency and immutable ledger ID at scale seven. Historical scale-two GBP scopes stay readable under their original IDs. An account request names a confirmed ledger, an address within it and an accounting type. Derive the normal side from the type. Persist the derived ID and refuse collisions. Keep existing addresses and mappings immutable. A derivable ID alone never grants access.

The server obtains the actor, tenant and administrative permission from current verified authority. Scope the retry key to tenant, operation and request ID. Bind canonical request content, derived identity and any parent ledger in the durable intent. Distinct requests cannot claim the same address or ledger identity. Preserve the original result for an identical authorised retry. Return a conflict on changed content without modifying the original. Check access before disclosing whether a resource exists.

## [Finite model](directory.allium)

| Transition | Server fact required | Durable effect |
| --- | --- | --- |
| Reserve | eligible means an authorised, well-formed request has atomically reserved both key and identity | Persist the immutable intent |
| Create | current means the reservation, authority, scope and exact content still match | Record uncertainty before attempting an idempotent create |
| Recover | current is freshly checked against the same intent | Keep the identity unchanged while reconciling an ambiguous write |
| Confirm | matched means current authority and authoritative readback agree on identity, ledger, type and creation evidence | Make the registration usable |

A refused transition preserves the durable state. A timeout or disconnect leaves the outcome unknown. Check for an existing exact record before any retry. A missing result never authorises a different key. A successful replay of an already confirmed request is a permission-checked read with no write. Confirming an account does not require its current balance to remain zero after subsequent transfers.

## Required implementation comparisons

Run the same cases with DynamoDB, Durable Objects and Firestore. Start from an empty namespace and verify that registration alone produces no transfer or opening balance. Check an explicit funding transfer separately. Race identical requests and distinct requests targeting one identity. Interrupt between each durable step, lose a successful response and retry after restart. Change tenant, role, parent, currency, type and payload independently. Compare authoritative IDs and counts before and after every refusal. Verify historical IDs, precision, normal sides, posted totals and cleanup.

The model assumes the classified input facts. It cannot prove permission checks, uniqueness across keys, storage atomicity, absence of postings, eventual recovery or successful execution against a provider. Guard-removal controls cover admission, exact creation, recovery and readback. Implementation comparisons and an independent qualification decision remain separate.
