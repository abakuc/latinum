# Closing a refused release · #102 proposal

This proposal answers the question that [#102](https://github.com/abakuc/latinum/issues/102) left open: after the ledger definitely refuses a released transfer, how can the rest of its scope settle again? Nothing here is approved until a person accepts the specification. It changes no frozen M3 input, no existing digest and no implementation. Only synthetic data is involved.

## Current behaviour

Since [#103](https://github.com/abakuc/latinum/pull/103), the worker reads the per-transfer results of `CreateTransfers`. Any status other than created or exists is a definite refusal. The worker records it in the sender journal as phase `refused` and never sends that batch again.

Reconciliation visits releases in outbox order and stops at the first error. A refused release therefore blocks every later release in its scope. No snapshot is produced, so `GET /ledger` and `GET /transfers` answer 503. `TestRefusedReleaseBlocksScope` in `cmd/sandbox/ledger_test.go` records this behaviour: with releases `one` and `two`, a refusal of `one` leaves `two` unsent and unjournalled across repeated reconciliations. Fail-closed is preserved, but the scope loses liveness permanently. The only remedy today is a new scope with a new ledger.

## Ledger facts the options must respect

- **Transient refusals burn IDs.** A refusal such as `exceeds_credits` marks the ID as failed. Every later create with that ID returns `id_already_failed`, so the same batch can never succeed. See [`id_already_failed`](https://docs.tigerbeetle.com/reference/requests/create_transfers/#id_already_failed).
- **Linked chains are all or none.** When any transfer in a linked chain fails, the others report `linked_event_failed` and none is created. A refused split plan therefore posts no leg.
- **Hold and post are separate batches.** Latinum sends the pending hold batch first and the post-pending batch second.
  - A refused hold leaves no posted and no pending effect.
  - A refused post after a successful hold would leave a pending amount outstanding. This lab sets no timeout, so the pending amount would never expire.
- **A refusal is definite only for the exact journaled payload.** A missing lookup row is never a refusal (see [contract](../../contracts/connected.md): "Never use a failed lookup as authority to send another transfer").

## Options

| Option | Summary | No double settlement | Conservation per account | Refunds bounded by original credits | Idempotency | Audit trail | Liveness |
|---|---|---|---|---|---|---|---|
| A. Status quo | The scope stays blocked forever. | Preserved | Preserved | Preserved | Preserved | Preserved | **Lost** for the scope |
| B. Automatic retry with new IDs | The worker derives fresh IDs (for example leg `hold-r1`) and resends. | **At risk**: a misclassified refusal or a racing original could settle twice. | At risk if both settle | At risk | **Broken**: the scoped transfer ID no longer names one effect | Weakened | Restored, but the cause (for example insufficient funds) usually repeats |
| C. Reversal or void | Compensate with opposite postings or void a pending transfer. | Preserved | **At risk** for a refused hold: it reverses something that never posted | **Broken** for a refused hold: the original credited nothing | Preserved | Preserved | Restored |
| D. Operator-closed refusal (recommended) | A person closes the refused release after the system proves nothing was posted or pending. Later releases then proceed, and a retry is a new instruction. | Preserved: closure requires every ID of the release to be absent, rechecked at each reconciliation | Preserved: the closed release contributes zero to every account | Preserved: a refund of a closed original is refused | Preserved: the closed transfer ID stays consumed | Preserved: nothing is deleted, and closure is an attributed event | Restored |
| E. Worker-closed refusal | As D, but the worker closes the release itself without a person. | Preserved | Preserved | Preserved | Preserved | Weaker: no accountable person | Restored without delay, but the worker would write approval state, which crosses the boundary where a worker cannot issue commands |

Option C stays relevant to one case only: a refused post after a successful hold. That case needs a void with its own derived ID and approval, and is out of scope here (decision 5).

## Recommended rule (option D)

1. **Refuse.** The worker records a definite refusal (journal phase `refused`) only from a create response for the exact journaled payload. Nothing else is recorded as a refusal.
2. **Close.** A permitted person issues a close action for the refused release, bound to its seal. The desk accepts the action only when the host establishes both of these facts:
   - every hold and post ID of the release has the journal phase `refused`, or has never been journaled;
   - an authoritative lookup of every hold and post ID returns no transfer.

   The item becomes `refused`. Its outbox entry, charge, votes and seal are kept. A closure record names the person, the time and the refused status codes.
3. **Recheck.** Every later reconciliation looks up the closed release's IDs again and expects none. It excludes the release from the expected account totals. If any ID appears, reconciliation fails closed as a discrepancy.
4. **Continue.** Reconciliation then proceeds to later releases in outbox order.
5. **Report.**
   - The snapshot lists a closed release in history as refused, with no reservation or settlement ID.
   - `GET /transfers/{id}` reports it as refused, never as settled and never as 404.
   - The balance and trial-balance totals are unchanged by it.
6. **Retry.** Never automatic. Sending the instruction again needs a new transfer ID, a new seal and full approval under the current limits.
7. **Dependants.** A refund or reversal whose original is a closed release is refused at proposal and at vote. If one was already released before the closure, it must be closed in the same way before reconciliation passes it, and it is never sent.

## Owner decisions

1. **Adopt option D.** Option E would close refusals without a person; option A keeps the status quo.
2. **Who may close.** The proposal: an administrator of the scope who is not the maker of the refused release, with one action. The alternative is two people.
3. **The charge.** The proposal: the refused release keeps counting toward the 24-hour limit until it expires. This is conservative and needs no limit arithmetic. The alternative restores the charge at closure, which reopens spending earlier but changes how the limit is reconstructed on recovery.
4. **The reference.** The proposal: the refused transfer's reference stays consumed, so a retry needs a new reference. The alternative releases the reference at closure.
5. **Refused post after a successful hold.** The proposal: out of scope. The release stays failed closed as a discrepancy until a separate void specification is approved.
6. **Status vocabulary.** The proposal adds the item status `refused` and the transfer report state `refused` to the approval state, the OpenAPI transfer shape and the snapshot history. These are additive changes.

## [Finite model](release.allium)

One instance is one released transfer that the ledger refused.

| Transition | Host fact required | Durable effect |
|---|---|---|
| Refuse | definite: a create response refused the exact journaled payload | Journal phase `refused` |
| Close | absent: no hold or post ID exists in the ledger; authorised: a permitted person closed the release, bound to its seal | Item status `refused` and a closure record |
| Recheck | absent, again at each reconciliation | None. A present ID fails closed. |

The invariants are: a release is refused only on a definite refusal, and a closed release is both absent from the ledger and authorised. Each guard has a removal control in the [platform supplemental manifest](../../proofs/platform-manifest.json).

The model assumes truthful classification of the host facts. It does not prove ledger behaviour, lookup completeness, limit arithmetic or the refund bound. Before this proposal, the model and its four controls passed a local frontend check (Allium 3.0.3 and Bend `--check-only` on linux-x64). Every control was refuted. A kernel verdict needs the protected supplemental run described in [proof scope](../../proofs/README.md), and is not claimed here.

## Required implementation comparisons

- Refuse the first of two releases with `exceeds_credits`. Before closure, the second is unsent (the current test). After closure, the second settles and the snapshot balances, with the refused release contributing zero.
- Refuse a linked split plan. Show that no leg exists, then close it.
- Attempt closure:
  - while any ID exists, or while the journal phase is `unknown` or `confirmed`;
  - by the maker;
  - by a non-administrator;
  - with a wrong seal;
  - twice.

  Each is refused, with unchanged state.
- Inject a transfer with a closed release's ID after closure. Reconciliation fails closed.
- Propose, vote on and release a refund of a closed original. Each is refused, and a refund released before the closure is never sent.
- Retry the same payee and amount as a new instruction. It needs fresh approval and is charged against the limit according to decision 3.
- Repeat on `aws`, `cloudflare`, `gcp` and `postgres` as local disposable profiles. Compare authoritative counts before and after every refusal.

## Out of scope

- Void of a pending transfer (decision 5), and automatic retry of any kind.
- Any hosted deployment or live ledger. The four profiles are local disposable profiles, not cloud support.
