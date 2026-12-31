# No account in minus, revision 1

Status: [approved](https://github.com/abakuc/latinum/pull/121#issuecomment-8258382035)
by the owner on 31 December 2026 and implemented in the headless host, the
sandbox, the demo and the Go client. It changes no frozen M3 input and no
existing journal entry. Only synthetic data is involved.

## The rule

**No account is ever in minus.** Every account has a normal side, debit or
credit. Its balance is counted on that side, and money held counts as spent.

| Normal side | Always true |
| --- | --- |
| Credit | Debits posted plus debits held are at most credits posted |
| Debit | Credits posted plus credits held are at most debits posted |

This includes the issuer. An issuer or a loan account is debit-normal, so
funds it has issued are a debit balance above zero, not a minus. It cannot
take back more than it issued. There is no option to turn the rule off.

## Problem

**The public API accepts an overspend.** An account holding 100 units can pay
out 5000. The normal side is only a label today. Every
application must therefore prevent it, and two applications that check first
and pay second can both pass the check.

**An engine refusal stops the tenant.** The host claims a journal slot before
it asks the engine. If the engine refuses, the slot has no result, so every
later request from that tenant returns `unknown` until an operator acts. An
overflow can cause this today. Enforcing the rule would make it common,
so the two must change together.

## How it is enforced

Three separate parts apply the rule.

1. **The engine refuses.** The host creates every new account with the engine
   flag for its normal side: `debits_must_not_exceed_credits` for credit and
   `credits_must_not_exceed_debits` for debit. The engine applies it to both
   sides of a transfer when it creates it, so concurrent requests cannot both
   spend the same funds.
2. **The host checks what it created.** After registration the host records
   that the account is protected only if the engine's own record has the
   exact flag.
3. **Reconciliation checks the arithmetic.** For every account it compares
   the flag and evaluates the table above from the engine's totals. Any
   account in minus is a `mismatch`, even if the journal agrees with it.

Registration requests and answers do not change. The host adds the protected
mark to its own result for the slot, not to the client's instruction.

A hold reserves funds at once, and incoming holds are not spendable. Capturing
or cancelling an existing hold is never refused by the rule, because the hold
already counted. The first entry in a ledger must debit a debit-normal
account and credit a credit-normal one. Nothing else has a balance to move.

### Cases that look like a minus

| Case | How it is recorded |
| --- | --- |
| Issuing funds | Debit the issuer. Its debit balance grows |
| Arranged overdraft | A loan. Debit loans, credit the customer, who then spends it |
| Chargeback or correction the customer cannot cover | Debit a receivable account, so the amount owed is visible |
| Repaying more than is owed | Refused. The loan account would be in minus |
| A loss larger than equity | Refused. The business is insolvent, which needs its own process |

### Where it applies

| Accounts | Today | Change |
| --- | --- | --- |
| Public API | None protected | Every new account |
| Sandbox, custom accounts | Both sides protected | None |
| Sandbox, `escrow` | Protected | None |
| Sandbox, `funding` and `beneficiary` | Not protected | Protected in new installations |
| `cmd/demo` fixture | None protected | All three protected |

### Accounts that already exist

The engine cannot add a flag to an existing account. An unprotected account
stays readable and is reconciled, including the arithmetic check. Existing
holds can be captured or cancelled. A new transfer or hold that names it is
refused as a `conflict`. To continue, start a new installation and issue
opening balances there. All installations today are disposable and synthetic.
The sandbox recognises an older installation by both unprotected accounts. It
sends nothing new there and reports a release that was never sent as an error.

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
| `exceeds_credits`, `exceeds_debits` | The account would be in minus |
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

`GET /reconciliation` also expects no transfer for a refused instruction. One
that appears is a `mismatch`.

## Compatibility

- Existing journal entries keep their exact bytes. Their accounts have no
  protected mark and are treated as described above.
- An older client treats `refused` as an unknown outcome and stops. That is
  safe but less useful.
- The client gains `ErrRefused` and the refusals reader.
- The readiness response lists `never-minus` as a capability, so a consumer
  can refuse to start against a host without it.
- An application that relies on an account going below zero is refused. That
  is the purpose of the change.
- Rolling back the host after a protected account or a refusal has been
  recorded is not possible, because the older host cannot read either result.
  It fails closed with `unknown` and posts nothing.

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
does not prove the rule itself, engine behaviour, balance arithmetic or
concurrency. Those need the comparisons below.

## Required implementation comparisons

Run these on a real engine for every supported provider profile.

- Spend exactly the available funds, then one unit more. Repeat for a hold.
- Return exactly what an issuer issued, then one unit more. Repeat for a hold.
- Try the first entry of a ledger on the wrong sides.
- Send seeded mixtures of every instruction. After each one, evaluate the rule
  for every account from the engine's totals.
- Race two debits that each fit but together do not. Exactly one posts.
- Capture and cancel a hold when no other funds remain. Both succeed.
- Refuse one leg of a linked pair. Neither leg exists.
- After each refusal, a valid instruction from the same tenant succeeds.
- Repeat, change and retry a refused instruction as described above.
- Stop the host after the refusal and before the record. Restart and recover.
- Return an error, a short response and an unlisted status. None is recorded
  as a refusal.
- Insert a transfer with a refused ID. Reconciliation reports a mismatch.
- Remove an account flag in the observed result. Reconciliation reports it.
- Observe an account in minus with a journal that agrees. Reconciliation
  reports a mismatch.
- Create an account whose engine record lacks the flag. It is not marked
  protected and cannot be used.
- Read a journal written before this change. Its bytes are equal, its accounts
  reconcile and new transfers on them are refused.
- Create a sandbox and a demo, and read back the flag of every account.
- Then extend the Ferenginar stress market to attempt an overspend and expect
  refusal, which allows its weakness W1 to be closed by review.

## Owner decisions

1. **Apply the rule to every account with no way to turn it off.** The owner
   asked for this on 31 December 2026.
2. **Let the host record a refusal without a person**, for this API only.
3. **Keep the refused request ID consumed.** The engine burns it for the
   commonest refusals, so reuse could not work consistently.

## Outside this revision

Closing accounts, interest, fees, insolvency and any production deployment.
