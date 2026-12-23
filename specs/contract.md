# Recovering a transfer and its projection

## Decision and boundary

A developer must be able to reproduce a committed transfer with a lost response, followed by consumer death before acknowledgement, without a cloud account. An extra database would obscure provider-specific atomicity. Use each provider's native store with identical acceptance tests. A synchronous dual write cannot establish a single commit across that store and the ledger. Use durable intent, stable identifiers, reconciliation and an idempotent consumer instead.

This milestone covers one synthetic, single-asset posting and one projection per consumer. Bank instructions, external funds, FX, live access, migrations and release are outside this packet. All changes start with an empty public history and synthetic fixtures.

## Authority and representation

TigerBeetle owns posted and pending financial state. A projection is a cached view with an as-of timestamp. It must never authorise a debit. The control store owns scoped identities, account mappings, instructions, audit, inbox and outbox. No PostgreSQL beside a provider store. The proposed `postgres` profile uses PostgreSQL as its only control store ([#98](postgres/README.md)). No direct browser or broker access to ledger credentials.

Use one transaction scope per tenant and ledger. Resolve the authenticated principal and ledger grant before lookup. Bind the scope to an immutable cluster identity and account pair. Use unsigned decimal strings for 128-bit identifiers and integer minor units, rejecting overflow, zero amounts, identical accounts and cross-ledger requests. Canonicalise the version, scope, operation, debit, credit, asset, scale, amount, code and flags. Persist these immutable fields with the allocated transfer ID. Never key by amount or wall-clock alone.

## Submission

1. Reserve the scoped operation key with a conditional create. Atomically store intent and audit. An identical request returns the recorded operation. A changed canonical payload conflicts. No network submit before durable reservation.
2. Commit the uncertain state before dispatch. A crash here may leave an unsent instruction. On lost reply or restart, use lookup and retry only the identical transfer with the original ID. Unknown, unavailable or ambiguous results never become a decline. Never send a replacement ID.
3. Confirm only on matched authoritative evidence. Compare all immutable request fields, including scope and cluster. A conflict requires investigation. Reject only on definitive evidence for this instruction that excludes a prior successful posting. Atomically persist outcome, version, audit and outbox. Consumer delivery can race the reply. Both paths must converge using version checks. No external calls inside a retryable database transaction.

## CDC and recovery

Before enabling traffic, verify the expected cluster, durable fanout exchange, projection queue, binding, dead-letter route and live bridge. Supervise the native TigerBeetle AMQP publisher separately from the consumer. Keep control-plane events on a different exchange. Account creation needs a separate control event.

Bind the inbox key to consumer, tenant, cluster, ledger, full event timestamp in nanoseconds, event kind and transfer ID. Resolve tenant through the trusted cluster mapping. Never use a delivery tag as event identity. Compare the canonical event payload on duplicate. Distinguish a pending transfer and its expiry. Preserve original bytes for diagnosis under restricted retention. Reject unrecognised versions and mismatched bindings into durable quarantine. No successful acknowledgement before durable handling.

Commit inbox, projection, audit and any outgoing intent atomically. A duplicate with the same payload may be acknowledged without a second effect. A conflict must not overwrite a prior receipt. Use a monotonically guarded snapshot per account, retaining older events for audit without regressing balances. A high watermark alone cannot demonstrate completeness. Detect gaps through reconciliation against the ledger. Back off on transient failure, bound retries and verify durable dead-letter delivery before disposing of the original. Rebuild from a retained source into a separate projection generation, compare before switching. A drained queue is not an archive.

## Local isolation and provider contracts

| Profile | Development dependency | Atomic boundary to demonstrate |
|---|---|---|
| AWS | Floci | DynamoDB conditional transaction |
| Cloudflare | Wrangler and Miniflare | One SQLite-backed Durable Object per tenant ledger |
| GCP | Floci GCP and comparison against Google emulators | Firestore transaction with retry-safe callback |
| PostgreSQL (proposed, [#98](postgres/README.md)) | Pinned PostgreSQL container | One PostgreSQL transaction per existing write set, with unique keys and guarded updates |

Run real TigerBeetle, RabbitMQ, bridge, gateway, API, console, synthetic OIDC and bank simulator locally. Cloudflare receives authenticated delivery from a Go relay. It must return durable success before broker acknowledgement. No cross-object atomicity is assumed. D1 and analytics are derived views only.

Use an isolated network with explicit endpoint allowlists, no live credentials, no metadata access, no remote bindings and denied external egress. Validate effective targets, redirects and resolution at connection time. Stop on drift. Use loopback-only host ports. Stop preserves volumes. Reset requires explicit disposable scope. Reject a live target before any dial. In hosted profiles keep the broker and ledger on suitable persistent infrastructure, including for Cloudflare. Test provider-specific infrastructure in separate disposable environments.

## Acceptance

Run the traces in conformance/traces.json and compare every finite row, including refusals, against the candidate decision core. Separately run the fault schedule in conformance/rig.md for every profile. A skipped provider is unknown. Model inputs are predicates that adapters must establish. A flag supplied by a caller is never evidence.
