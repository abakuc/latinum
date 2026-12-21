# Partial settlement proposal

Goal latinum-escrow, proposed successor to [revision one](goal.md).
The private canonical revision digest is `sha256:690ce64776ce982a8fabe375ea054c5fb0f6d2585af31ded27029819b6067b33`. The proposal changes
only the settlement criterion and revision metadata. Preserve the unresolved
reconciliation interval. A different example with revision number two is
not interchangeable with this digest. No funding or release authority follows.

Settle a positive integer amount at most once against the original live
reservation. Reject excess capture. Post the captured amount on both sides
and release the entire remainder. Identical retries preserve one effect
through recovery.

## Comparison boundary

One [settlement session](../specs/settlement.allium) covers one reservation.
Reserve requires the confirmed tenant, asset, scope, live pending transfer,
actors and permissions. Partial requires an unchanged eligible binding and
a canonical positive whole amount strictly below the hold. Full settlement
uses the existing path. Confirm requires exact independent readback of
posting identity, amount, accounts, ledger and pending resolution with the
debit and credit sides each increased by the capture and both pending
sides decreased by the full hold. A lost reply leaves the outcome unknown.
Retry the original immutable intent and refuse changed contents, a second
capture or a subsequent void. No partial refund is implied.

Exercise a reservation of 70 units and a capture of 41. Require 29 released,
41 posted, zero remaining pending, exactly one resolution and unchanged
results after replay. Reject zero, fractional input, 71, foreign and resolved
references. Removing the withinHold guard must admit a forbidden transition
and fail proof checking. The [arithmetic](../proofs/Reference.lean) assumes
correct host classification. A finite model alone cannot establish engine effects.

## Impact

Recheck settlement, reservation, retries, recovery, projection, statement and
conservation comparisons on the new subject. Preserve source and control
digests for the existing profiles. Byte equality is only potential reuse.
Require Vinculum's revision impact and POR comparisons against a full run
before reporting any reuse or savings. Keep #47 open pending its prerequisites,
the rig and the independent verification decision. This proposal authorises
no activation or change to frozen M3 subjects.
