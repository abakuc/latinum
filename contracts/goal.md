# Escrow goal, revision one

The customer objective is to operate a self-hosted escrow ledger whose financial
integrity, recovery and operations can be verified independently. This example
sits outside the package-free financial core. The canonical Goal Contract v1
subject for #46 is latinum-escrow revision 1, SHA-256
`afdfba8da2ba1e200884b36d4a2149378a0f59d071dd747bcc3520dff90fd38e`.
The digest selects the exact contract held by the programme owner. This public
crosswalk does not copy private programme inputs or establish approval.

## Evidence crosswalk

The frozen public source is [e93e57d](https://github.com/abakuc/latinum/tree/e93e57d6dc4d0dbb198513553dfbe0dbd7bc82eb).
Each row selects the entire model record, including its pinned source, initial
state, required guards and mutation controls. Compute the record hash with
`jq -cS --arg n NAME '.[]|select(.name==$n)' FILE | sha256sum` including
the final LF. Use [the default profile](../proofs/local-verification-manifest.json)
except for latinum-pending which uses [the lesson profile](../proofs/tigerlings.json).
The model checks only part of each goal. No single finite pass covers an entire
financial clause.

| Clause | Record | Record SHA-256 | Required rule | Evidence | Goal result | Remaining gap |
|---|---|---|---|---|---|---|
| accounts | latinum-directory |  | Confirm | F+C | unknown | Durable identity across all lifecycle operations |
| auditability | latinum-projection |  | Commit | F | blocked | Externally attested actor and time coverage |
| cancellation | latinum-pending |  | Void | C | unknown | Lesson proof and end-to-end cancellation |
| conservation | latinum-ref-split |  | Apply | F | unknown | All supported operations |
| duplicate-handling | latinum-ref-outcomes |  | Exists | F+C | unknown | Retry equivalence across the whole escrow workflow |
| reconciliation | latinum-projection |  | Observe | F | blocked | Independent balance observation |
| recovery | latinum-submission |  | Retry | F+C | blocked | Fault schedule under external custody |
| reservations | latinum-ref-modes |  | Hold | F+C | unknown | Contended spending under holds |
| settlement | latinum-ref-modes |  | Settle | F+C | unknown | Independent comparison of the reservation bound |
| transfers | latinum-plan |  | Settle | F+C | unknown | All refusal paths and cross-ledger isolation |

F selects the finite verification result archive for run 50795236936,
SHA-256 `3faabb7a3146aabc9ba72d5adc21b0150598c3895cf6fb970466073f459ea371`.
C selects all three synthetic archives in [connected run 50793275354](https://github.com/abakuc/latinum/actions/runs/50793275354)
on 6c83d21a985e8f742d3bec30c839792184b924ea. The run logs contain the host
checks. Archive identities alone give no evidence of a specific ledger effect.

| Profile | Archive SHA-256 |
|---|---|
| connected-gcp | `08c63e256aec3382b40a7e067ba05253baa793587051193a6c82be71bebc4a5a` |
| connected-cloudflare | `a7a78876dd72fb74c9c9338a4b55a630eb434b63fb7b621d2ad9b365aece6bcb` |
| connected-aws | `817b409303b5078b16921818997a100c5ca54da27e18a14c4f96f03f8b9d6266` |

A missing receipt makes its comparison unknown. A contradictory observation
fails the affected check. A positive result is limited to the checked claim.
The independent gate remains blocked on #1 even when all local inputs exist.
Keep the reconciliation period unresolved pending an owner decision. This
inventory supplies inputs for Vinculum #283. It cannot issue a qualification
or a release decision. A separate partial-settlement proposal must explicitly
change the capture requirement and bind impact and full replay results.
