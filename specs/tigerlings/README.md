# Ledger exercises and proof obligations

This is an original Abakuc companion to [Tigerlings at c8cf6a5](https://github.com/tigerbeetle/tigerlings/tree/c8cf6a5f495783498c023d5582dd4b5f8023ff66/exercises). The upstream exercises and solutions remain upstream. The numbers below identify topics. The examples use synthetic data and have no connection to a bank. Exercise 015 is a placeholder in the pinned tutorial. The filtered query is our extension. File 999 is a closing message and has no ledger behaviour.

Start with [pending](pending.allium). From available, Reserve with funded=yes moves to held. Partial with samePending=yes, live=yes and withinHold=no must leave the hold unchanged. Change only withinHold to yes and it must resolve to reduced. A second resolution must fail. For a hold of 70 and a capture of 25 the model assumes a correct comparison. The [Lean theorem](../../proofs/Tigerlings.lean) shows that returning the unused 45 and charging 25 conserves the original amount.

## Exercise map and engine checks

Each row gives an acceptance case and a challenge for a future implementation comparison. Start each case with fresh state. For an expected refusal compare both the result and the unchanged state. The examples specify what to measure. They are not an execution report.

| ID | Contract | Positive case and challenge |
|---|---|---|
| 000 | [Acquire](bootstrap.allium) | Check the pinned executable hash and version. A changed byte blocks use. |
| 001 | [Format](bootstrap.allium) | Format a new single-replica data file. A second attempt must preserve its identity. |
| 002 | [Start](bootstrap.allium) | Connect to the configured cluster. A different identity fails readiness. |
| 003 | [Create](accounts.allium) | Allocate a new account. A reused ID cannot overwrite its code. |
| 004 | [AddPeer](accounts.allium) | Create distinct accounts together. Count accepted members separately from repeats. |
| 005 | [Post](accounts.allium) | Move 37 units between peers. Verify both deltas and reject a self-transfer. |
| 006 | [Validate](ledger.allium) | Debit and credit in ledger 4. Substituting a ledger 5 destination must fail. |
| 007 | [Resolve](ledger.allium) | Resolve two named units separately. Never infer a mapping for an unknown currency. |
| 008 | [Partial batch](batch.allium) | A valid first event survives an invalid unlinked second event. Check its error index. |
| 009 | [Homogeneity](batch.allium) | Submit accounts and transfers separately. Reject a mixed client batch. |
| 010 | [Limit](batch.allium) | Chunk a request of capacity plus one. Reject an oversized unsplit request using the selected client's limit. |
| 011 | [Retry](identity.allium) | Repeat the same ID and amount. Change only the amount and require conflict with no added effect. |
| 012 | [Deposit](balance.allium) | Post a credit of 80 and a debit of 13. Check gross totals and net credit of 67. |
| 013 | [Lookup](balance.allium) | Request an existing and absent ID. Match by identity and do not invent a zero record. |
| 014 | [History](balance.allium) | Enable history before posting. Compare successive balances and challenge the same request without history. |
| 015 | [Filter](balance.allium) | Query the target ledger after a cursor. Exclude an older row and a different ledger. |
| 016 | [Withdraw](balance.allium) | Spend the remaining credit exactly. A further unit must exceed the debit limit. |
| 017 | [Scale](units.allium) | Represent 7.04 as 704 at scale two. Refuse 7.041 without a rounding policy. |
| 018 | [Classify](units.allium) | Bind codes by operation. Reject an unknown code at the application boundary. |
| 019 | [Record](units.allium) | Look up the server timestamp. Reject a client timestamp on ordinary creation. |
| 020 | [Correlate](identity.allium) | Round-trip a reference above 2^64. A truncated reference cannot identify the same operation. |
| 021 | [Rollback](chain.allium) | Break the last leg of a linked chain. Verify no earlier transfer survives. |
| 022 | [Split](chain.allium) | Split 90 into 20, 30 and 40. Challenge a missing leg and compare all balances. |
| 023 | [Exchange](chain.allium) | Link two currency-local transfers. Break one and verify rollback in both ledgers. Never add unlike units. |
| 024 | [Capture and void](pending.allium) | Resolve separate holds by posting and voiding. Reject a second resolution or wrong pending ID. |
| 025 | [Expire](pending.allium) | Compare capture while live with capture after authoritative expiry. Do not infer expiry from client time. |
| 026 | [Partial](pending.allium) | Resolve 25 of 70 and release 45. Challenge a capture of 71. |
| 027 | [Sweep](bounds.allium) | Sweep a credit and a debit balance in opposite directions. Check both net zeros and challenge reversed flags. |
| 028 | [Threshold](bounds.allium) | Temporarily move and restore 40 with 40 available. Fail with 39 and check the control account. |
| 029 | [Upper bound](bounds.allium) | With 35 of 50 used, admit 15 and refuse 16. Check control balances return to baseline. |
| 030 | [Correction](correction.allium) | Preserve the original 73. Link an opposite adjustment of 13 to obtain 60, or reverse all 73. Challenge an unrelated reference. |
| 031 | [Request limit](quota.allium) | Admit the last request slot, refuse the next and reopen only after expiry. |
| 032 | [Bandwidth](quota.allium) | With 12 bytes remaining allow 12 and refuse 13. Release only expired reservations. |
| 033 | [Spend limit](quota.allium) | Link payment to quota consumption. If the quota leg fails the payment must roll back. |

## What to verify

The [manifest](../../proofs/tigerlings.json) pins 12 finite Allium models, initial valuations, required states and guard removals. The [transition cases](../../conformance/tigerlings.json) identify each rule by exercise. From the stated stage require acceptance with every listed flag set to yes. Flip one flag at a time and require rejection with no state change. Also challenge each event at every other stage. Branches represent alternative scenarios. A journey through different exercises is not one account's lifecycle.

Run `allium check specs/tigerlings` with Allium 3.0.3. For proof checking use the pinned Bend 2.0.37 and BendTT evaluator with the separate lesson manifest. Require agreement with the independent interpreter over all valuations, rejected guard removals and a rejected false proof. Preserve the original Latinum release model manifest separately. Run `lean -DwarningAsError=true proofs/Tigerlings.lean` with Lean 4.34.0 for the arithmetic and first-write lemmas.

Flag values are assumptions supplied by the adapter. In particular an accepted Conflict or Rollback records a refusal of the attempted posting. A rejected model event leaves the current state intact. The finite proofs do not compute balances, measure time, verify server behaviour or prove the truth of those inputs. The Lean file proves conditional identities over natural numbers, without machine overflow, currency pricing, clock precision or a refinement proof to the finite models. A successful model run cannot establish that any script, client or database implements the model.
