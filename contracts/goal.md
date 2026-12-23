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
| accounts | latinum-directory | fc15eacd6182359bae4aad56c2abb3cf6777b9d0f376f6c863b68dc6e85e210c | Confirm | F+C | unknown | Durable identity across all lifecycle operations |
| auditability | latinum-projection | 0dbaf2c17978e74d35ed80f35382f6239df4583e9ade13310a6c2fd67c599fd2 | Commit | F | blocked | Externally attested actor and time coverage |
| cancellation | latinum-pending | b50e9352f9e3aba9a8008924d6b0334e693cc3879be6c14a18dae190797d2569 | Void | C | unknown | Lesson proof and end-to-end cancellation |
| conservation | latinum-ref-split | dc81c8b0b8f7c8e23790171f0b0c722f3f67bc5cb0f3b526dc4a1f870a7ad2d3 | Apply | F | unknown | All supported operations |
| duplicate-handling | latinum-ref-outcomes | 34cc53f5f5153031fff59748d583ffe2e067750d40b7e278a647bba5fe4ec693 | Exists | F+C | unknown | Retry equivalence across the whole escrow workflow |
| reconciliation | latinum-projection | 0dbaf2c17978e74d35ed80f35382f6239df4583e9ade13310a6c2fd67c599fd2 | Observe | F | blocked | Independent balance observation |
| recovery | latinum-submission | 9cbc635fbb1b05f5ccb39451fe3c8e8f87b8200971d9e82c52ef71a9b21ba625 | Retry | F+C | blocked | Fault schedule under external custody |
| reservations | latinum-ref-modes | 81e8fbdd35fcd1d4a741cab30b51eb1d1f46db99983cc6f8fdb54463c5c57a58 | Hold | F+C | unknown | Contended spending under holds |
| settlement | latinum-ref-modes | 81e8fbdd35fcd1d4a741cab30b51eb1d1f46db99983cc6f8fdb54463c5c57a58 | Settle | F+C | unknown | Independent comparison of the reservation bound |
| transfers | latinum-plan | 69d0392a27d3312164f011fe9740d4e389b42328b028f50d3e24701052aa5cf2 | Settle | F+C | unknown | All refusal paths and cross-ledger isolation |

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

The postgres profile was added after that run (#98). Its archive comes from
[connected run 51326951591](https://github.com/abakuc/latinum/actions/runs/51326951591)
on 8147098a8ae2b55ff77b8d7b26717acf2e07430e, where all four profiles passed. It
is a provider-profile record only: it changes no goal result above, which
remain bound to the frozen source and run 50793275354.

| Profile | Archive SHA-256 |
|---|---|
| connected-postgres | `1c2d6afa614278f2f624d8f967d1c124d7b4f327b0572de9bfb3ae174c84cbac` |

A missing receipt makes its comparison unknown. A contradictory observation
fails the affected check. A positive result is limited to the checked claim.
The independent gate remains blocked on #1 even when all local inputs exist.
Keep the reconciliation period unresolved pending an owner decision. This
inventory supplies inputs for Vinculum #283. It cannot issue a qualification
or a release decision. A separate partial-settlement proposal must explicitly
change the capture requirement and bind impact and full replay results.
