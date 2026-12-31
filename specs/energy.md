# Metered delivery and fleet credit, revision 1

Proposed synthetic contract under [ADR 0002](../docs/adr/0002-energy.md).
The [existing transfer contract](contract.md) continues to govern submission and recovery.

## Admission

Use two fresh, distinct ledger IDs under one authenticated tenant. Bind each
to an immutable asset definition including kind, unit, scale and revision.
KWH means energy in kilowatt-hours at scale seven. GBP means money at scale
seven. Require an explicit energy grant and a separate financial grant.
A three-letter identifier alone grants no currency semantics or authority.
Reject unsupported profiles before dispatch. Preserve all historical scopes,
IDs, approvals, limits and encodings. No automatic funding or escrow accounts.

Create zero-total accounts. The source roles are debit-normal, the destinations
credit-normal. Both sources can accumulate debits within their authorised
limits. The fleet account records allocated expense, with no cash withdrawal.

| Book | Debit | Credit | EV-01 amount in integer units |
| --- | --- | --- | --- |
| KWH | connector supply | vehicle consumption | 330000000 |
| GBP | fleet expense | driver payable | 23100000 |

Consumption is cumulative connector delivery. Battery inventory, state of
charge, losses and physical provenance cannot be inferred from these accounts.

## From observation to instruction

The domain host admits a final pair from one authorised dedicated import
register, ordered by observation time and sequence, with uninterrupted
session binding and no reset. Persist source identity, event IDs, digests,
timestamps and units outside the book. Identical duplicates have no effect.
Quarantine conflicting duplicates, missing boundaries, regressions and
ambiguous binding. A zero delta ends with no posting. Battery observations
alone never create instructions.

For EV-01, 133000 − 100000 = 33000 Wh. Multiply whole Wh by 10000 to
obtain scale-seven KWH units. Multiply Wh by the scale-seven GBP rate
700000 per kWh and divide by 1000 exactly. Check intermediate and output
bounds. Refuse inexact amounts. Require one tariff and one eligible fleet
assignment covering the full interval for the credit. Missing pricing or
eligibility evidence leaves valid delivery intact and credit unresolved.
Confirmed ineligibility closes the credit as excluded with a reason.

## Recovery and comparison

1. Persist the canonical plan before sending. Key each original instruction
   by tenant, ledger, session and purpose. Bind its immutable payload to the
   accounts, asset definition, amount, evidence digests and applicable policy,
   assignment, tariff and package revisions. Refuse changed content under
   the same identity. A new rate must never create a second original credit.
2. Submit delivery through the authorised host. Require matched readback
   before releasing the independently authorised credit. Use immediate
   postings in this comparison. Preserve the existing approval requirements.
3. After interruption, look up the original ID and compare every field.
   Missing or unavailable evidence leaves the outcome unknown. A mismatch
   stops processing. Never resubmit an uncertain effect automatically.
4. Compare both account histories against the plan, including counts, signed
   totals and zero pending. A balanced book alone cannot establish the right
   amount. An interrupted credit leaves delivery posted. Preserve conflicting
   late readings for review. Corrections require a separately authorised
   linked adjustment outside revision 1.

## Required controls for implementation

Mutate the asset, scale, tenant, one endpoint, amount and evidence digest
individually. Each must fail admission or comparison. Simulate duplicate
close, crash between books, accepted credit with lost response, unavailable
lookup and a balanced duplicate pair. Only complete, exact readback can
reconcile EV-01. Retain the existing escrow and marketplace comparisons.

## Run the synthetic recovery comparison

From the repository root, use a fresh EV-01 trace emitted by the simulator,
or exercise the pinned copy with the following command.

```sh
make verify-energy EV01_TRACE=domains/energy/ev01.json
```

The test creates a private directory, two distinct synthetic grants and a
Unix socket. The client checks the exact [pinned plan](../domains/energy/ev01.json)
before opening the socket. Its identity covers this one fixture and one
disposable run per isolated store. Reusing a store for another run is unsupported.

The client syncs the plan and each transfer intent before dispatch. A restart
after intent creation but before sending can leave a missing effect. This
requires investigation. Do not delete the intent or reissue a transfer.
Readback compares each full statement and reconciled account pair. Each
book has its own observation time. Concurrent writers are outside this rig.

Local tests use the headless handler with a memory store and engine double.
The disposable provider comparison in CI runs the credit reply fault with a
fresh TigerBeetle replica and the profile store. The test restarts the client
process while the ledger handler stays up. Neither path connects to a charger
or a payment provider. The headless profile has no production approval service.
Live release, other plans and settlement of partial or corrected sessions
remain outside this comparison.

## Public EV-01 interchange

The v1 comparison consumes one compact UTF-8 JSON object on stdin. The
[canonical example](../domains/energy/ev01.json) fixes key order, case,
endpoints, scale, integer strings and posting order. Ignore outer whitespace
only. This is an allowlisted synthetic plan. Other scenarios require a new
contract revision. No HTTP route or account grants are implied.

The evidence field is lowercase SHA-256 over the following compact JSON array
without a trailing newline. Normalise sequence order and collapse identical
duplicates before encoding. Changes to these fixed facts invalidate the plan.

```json
["EV-01",1,"session-1","connector-1-import","vehicle-1",{"Revision":1,"Eligible":true,"Driver":"driver-1","Fleet":"fleet-1"},{"Revision":1,"gbp7_per_kwh":"700000"},[{"ID":"open","Sequence":1,"At":"2026-12-01T00:00:00Z","Wh":"100000"},{"ID":"close","Sequence":2,"At":"2026-12-01T05:00:00Z","Wh":"133000"}]]
```
