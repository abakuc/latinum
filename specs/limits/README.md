# Account limits and final refusals, revision 1

Status: proposed. Nothing here is approved or implemented. It covers the
versionless headless API and the public Go client only. It changes no frozen
M3 input and no existing journal entry. Only synthetic data is involved.

## Problem

**The public API accepts an overspend.** An account holding 100 units can pay
out 5000. The normal side is a classification and sets no limit. Every
application must therefore prevent it, and two applications that check first
and pay second can both pass the check.

**An engine refusal stops the tenant.** The host claims a journal slot before
it asks the engine. If the engine refuses, the slot has no result, so every
later request from that tenant returns `unknown` until an operator acts. An
overflow can cause this today. A balance limit would make it common, so the
two must change together.

## Account limit

Registration of an account takes one new optional field.

```json
{"kind":"account","requestId":"W","ledger":80001,"account":"wallet","normal":"credit","limit":"covered"}
```

| Value | Meaning | Engine flag |
| --- | --- | --- |
| Omitted | No limit, as today | None |
| `covered`, normal side credit | Debits posted and held never exceed credits posted | `debits_must_not_exceed_credits` |
| `covered`, normal side debit | Credits posted and held never exceed debits posted | `credits_must_not_exceed_debits` |

Any other value is invalid. The engine enforces the limit when it creates the
transfer, so concurrent requests cannot both spend the same funds. A hold
reserves funds at once. Incoming holds are not spendable. Capturing or
cancelling an existing hold is never refused by the limit, because the hold
already counted.

A limit is fixed at registration. The engine cannot change it later. Adding
one to an existing account means registering a new account and moving the
balance by an ordinary transfer.

### Choosing a limit

| Account | Limit |
| --- | --- |
| Wallet, escrow, prepaid balance | `covered` |
| Issuer, funding source, loan receivable, settlement | Omitted. It is the other side of someone else's balance |
| Current account with an arranged overdraft | `covered`, with the overdraft lent to it by an explicit transfer from a loan account |

An arranged overdraft is a loan. Recording it as one shows who lent it and how
much is outstanding. This revision adds no numeric floor below zero.

A chargeback or correction that the account cannot cover must not bypass the
limit. Debit a receivable account instead, so that the amount owed is visible.

## Final refusal

1. The host claims the journal slot and sends the exact instruction, as today.
2. A refusal is **definite** only when it comes from a create response for
   that exact instruction and has a status listed below. An error, a missing
   reply, an unlisted status or a missing lookup row is never a refusal.
3. Before recording it the host looks up every transfer ID in the instruction
   and requires all of them to be absent.
4. The host records the refusal and its codes as the result of that slot. The
   tenant can then continue.
5. The client receives `409 "refused"`.

| Status | Listed because |
| --- | --- |
| `exceeds_credits`, `exceeds_debits` | The account limit |
| `overflows_debits`, `overflows_credits` and their `_pending` and `_posted` forms | The totals would not fit |
| `linked_event_failed` | Only beside a listed status in the same linked pair |
| `id_already_failed` | The engine refused this ID before and the host stopped before recording it |

A refused instruction has no financial effect. It keeps its slot and its
request ID. This differs from `conflict` and `denied`, which record nothing
and leave the ID free. The same instruction sent again returns `refused` and
is not sent to the engine. Changed terms under the same ID return `conflict`.
A new attempt needs a new request ID. The host never makes one.

If the host stops between the refusal and the record, the slot stays open and
only the identical instruction can continue, as today. It is sent again. The
engine either refuses it, or accepts it if the condition has since cleared for
a status that does not burn the ID. Both are correct single outcomes.

A refused hold cannot be captured or cancelled. A refused debit does not count
towards the hourly limit.

## Reading refusals

`GET /statements` lists only instructions with a financial effect or a
registration, as today. `GET /refusals?ledger=N&offset=O&end=E` lists refused
instructions with their codes, using the same paging. Without it a client
could not explain a gap in its own request IDs.

`GET /reconciliation` checks each registered limit against the engine's
account flags. It expects no transfer for a refused instruction. One that
appears is a `mismatch`.

## Compatibility

- Existing journal entries keep their exact bytes, because the new field is
  absent from them.
- An older client treats `refused` as an unknown outcome and stops. That is
  safe but less useful.
- The client gains `ErrRefused`, the limit field and the refusals reader.
- The readiness response lists `limits` as a capability, so a consumer can
  refuse to start against a host without it.
- Rolling back the host after a refusal has been recorded is unsafe, because
  the older host cannot read that result. It fails closed with `unknown`.

## Difference from refused releases

[Closing a refused release](../refusal/README.md) needs a person, because a
release was approved by people and its closure changes approval state. Here
the caller is waiting for the answer and no approval state exists. The host
therefore records the engine's own answer without a person.

## Finite model

The [model](outcome.allium) covers one claimed instruction. It posts only on a
matched result. It is refused only when the refusal is definite and the
transfer is absent, and absence is rechecked later. Four guard removals are in
the [separate record](../../proofs/limits-manifest.json), which is not
registered. The model assumes the host classifies those facts correctly. It
does not prove engine behaviour, balance arithmetic or concurrency.

## Required implementation comparisons

Run these on a real engine for every supported provider profile.

- Spend exactly the available funds, then one unit more. Repeat for a hold and
  for a debit-normal account.
- Race two debits that each fit but together do not. Exactly one posts.
- Capture and cancel a hold when no other funds remain. Both succeed.
- Refuse one leg of a linked pair. Neither leg exists.
- After each refusal, a valid instruction from the same tenant succeeds.
- Repeat, change and retry a refused instruction as described above.
- Stop the host after the refusal and before the record. Restart and recover.
- Return an error, a short response and an unlisted status. None is recorded
  as a refusal.
- Insert a transfer with a refused ID. Reconciliation reports a mismatch.
- Change an account flag in the observed result. Reconciliation reports it.
- Read a journal written before this change. Its bytes and results are equal.
- Then extend the Ferenginar stress market to expect these refusals, which
  allows its weakness W1 to be closed by review.

## Owner decisions

1. **Adopt the optional `covered` limit**, off by default. Making it the
   default would be safer for new users but would change existing behaviour.
2. **Let the host record a refusal without a person**, for this API only.
3. **Keep the refused request ID consumed.** The engine burns it for the
   commonest refusals, so reuse could not work consistently.

## Outside this revision

A numeric overdraft floor, changing or removing a limit, closing accounts,
interest, fees, the connected sandbox and any production deployment.
