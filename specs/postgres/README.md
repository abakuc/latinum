# PostgreSQL control-plane store · #98 proposal

This contract proposes a fourth connected profile, `postgres`, for [#98](https://github.com/abakuc/latinum/issues/98). It does not change any frozen M3 input. The M3 review packet reads [the transfer recovery contract](../contract.md) at its pinned revision, so the amendment below leaves that packet verifiable. Nothing here is approved until a person accepts the specification. No implementation, hosted deployment or release follows from this document.

## Control plane and data plane

TigerBeetle's [system architecture](https://docs.tigerbeetle.com/coding/system-architecture/) puts TigerBeetle in the data plane, the hot path for transfers, balances, limits and double-entry consistency. A general purpose database beside it forms the control plane, for the records and metadata around the ledger. TigerBeetle names PostgreSQL as an example of that database.

In Latinum, TigerBeetle remains the only owner of posted and pending financial state. The control plane is currently split in two:

- The provider store holds scoped receipts, audit, inbox, outbox, projections, release and batch records, and registration intent, identity and slot records. It uses DynamoDB on `aws`, a Durable Object on `cloudflare` and Firestore on `gcp`.
- Local SQLite holds the rest on every profile. This covers identity (`users`: invitations, credentials and signature counters), approvals and workspace state (`events`, `observations`, `directory`), the sender journal (`sends`) and reconciled snapshots (`snapshots`).

The `postgres` profile keeps both parts in PostgreSQL. This is one native store for the profile, not an extra database beside a provider store. The other three profiles are unchanged.

## Preserved obligations

Every obligation that applies to the existing stores applies unchanged.

- **Receipts.** Each write set is immutable, and its first record is the conditional receipt. Side records (audit, inbox, outbox, registration identity and slot) commit in the same transaction as the receipt or not at all. A repeat with an equal canonical value is a duplicate with no second effect. A different value is a conflict and never overwrites the receipt. A missing record reads as absent and never as a refusal.
- **Sender journal.** Commit an uncertain entry durably before each send. Acknowledge a commit only after PostgreSQL reports it durable: `synchronous_commit` must be `on` or stronger, with `fsync` and `full_page_writes` enabled. This is at least as durable as SQLite with `synchronous=FULL`. On restart, re-read the journal and look up the original IDs before any retry. Never send a replacement ID. A missing replica with a populated journal fails closed.
- **Events.** Versions per scope are unique and strictly ordered, with key `(scope, version)`. Never rewrite or delete an event.
- **Snapshots.** A snapshot per scope never regresses to a lower version. Older events stay available for audit.
- **Identity.** A signature counter only increases. An invitation is redeemed at most once, including under concurrent redemption. Credentials in every lab and CI run are synthetic, and no value is logged.
- **Isolation.** Run a pinned PostgreSQL image in the same isolated network as the other profiles. Use loopback-only host ports, no external egress, no live credentials and disposable volumes. Reject a live target before any dial.

## Isolation level · reviewer decision

This section proposes the transaction isolation level for each kind of write. The reviewer decides it before implementation.

| Write | Proposed mechanism | Argument |
|---|---|---|
| Receipt and its side records, journal entry, event append | Insert-only tables with primary or unique keys, one transaction per write set, under `READ COMMITTED`. Insert the receipt with `ON CONFLICT DO NOTHING`, then read the stored value back to classify it as written, duplicate or conflict. | No row is ever updated, so the only race is two inserts of one key, and the unique index serialises those. The loser sees the winner's committed row on read-back. A conflict leaves the transaction without side records. |
| Journal phase change (`unknown` to `confirmed` or another terminal phase) | A conditional `UPDATE ... WHERE id = $1 AND payload = $2 AND phase = 'unknown'`, checking that exactly one row changed, under `READ COMMITTED`. | The guard is in the `WHERE` clause, so a concurrent change makes the row count zero and the caller re-reads. No lost update is possible. |
| Snapshot advance | A conditional upsert that writes only when the new version is greater than or equal to the stored one, checking the row count. An equal version refreshes the same snapshot; a lower version is refused. | This gives non-regression without a read-modify-write window. |
| Signature counter, invitation redemption | A conditional `UPDATE` on the current value (`counter < $new`, or `invitation IS NOT NULL AND expires > $now`), checking that exactly one row changed. | It gives a monotonic counter and single use under concurrency without `SERIALIZABLE`. |
| Any other read-modify-write that spans rows | `SERIALIZABLE`, with a bounded retry on serialisation failure, and no external call inside the transaction. | This is the fallback where a single-row guard cannot express the rule. |

The proposal therefore needs no `SERIALIZABLE` transaction for any write that exists today. If a future write cannot be expressed as an insert or a single guarded row change, it must use `SERIALIZABLE`.

## Atomic boundaries and schemas

The design assumes no atomicity across stores. On the other profiles, no transaction spans the provider store and SQLite. The `postgres` profile must not quietly depend on such a transaction. Keep the former provider-store records and the former SQLite data in separate schemas of one database. Use exactly one transaction for each atomic boundary that exists today, and none that spans both schemas. Adopting a cross-schema transaction needs a separate specification change that applies to all profiles.

## [Finite model](journal.allium)

One instance is one send recorded in the sender journal.

| Transition | Server fact required | Durable effect |
|---|---|---|
| Journal | committed means the uncertain entry is durably committed before any send | Record the entry |
| Dispatch | reachable means the replica and journal are both present | Send the exact journaled batch |
| Resume | reachable is checked again after a restart or lost reply | Look up the original IDs; never a replacement |
| Confirm | readback means an authoritative lookup matches every immutable field | Mark the entry confirmed |

A refused transition preserves the durable state, so a missing replica with a populated journal stops rather than sending. The invariants are: durability before a send, replica presence before and after a send, and readback before confirmation.

The model assumes truthful classification of input facts. It cannot prove PostgreSQL durability, isolation, uniqueness, atomicity or recovery. Each guard has a removal control in the [platform supplemental manifest](../../proofs/platform-manifest.json). Before this proposal, the model and its four controls passed a local frontend check (Allium 3.0.3 and Bend 2.0.37 `--check-only` on linux-x64). Every control was refused. A kernel verdict needs the protected supplemental run described in [proof scope](../../proofs/README.md), and is not claimed here.

## Required implementation comparisons

- Run the full connected matrix on `postgres`, with the existing negative controls: a retry with a fresh ID, an early acknowledgement with no inbox receipt, a duplicate effect and an attempted egress.
- Race identical and distinct write sets on one key, and verify a single receipt.
- Kill the process between the uncertain entry and the send, and between the send and the result. Recovery must find the original IDs with no duplicate effect.
- Race counter updates and invitation redemptions.
- Attempt a snapshot regression.
- Compare authoritative counts before and after every refusal.
- Keep the comparison corpus and approved fixtures unchanged for `aws`, `cloudflare` and `gcp`.
- Add a `connected-postgres` digest to [the goal record](../../contracts/goal.md) through its own review. This proposal changes no existing digest.

## Out of scope

- Hosted deployment, including managed PostgreSQL. This is a containerised profile like the other three and is not cloud support.
- Cloud-specific Azure or Oracle stores. Add one only when a named customer needs it and that need is recorded as a documented gap.
- Hosted-profile concerns: IAM, persistent broker and ledger infrastructure, backup and disaster recovery.
