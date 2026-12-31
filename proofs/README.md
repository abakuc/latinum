# Finite model scope

The manifest pins the Allium 3 sources, initial valuations, required inputs, pre-states and guard removals. Allium 3.0.3 and Bend 2.0.37 are the proposed tool versions. Run `allium check specs/submission.allium` and repeat for delivery and isolation. A syntax check alone establishes no invariant.

| Model | One instance represents | Safety obligations |
|---|---|---|
| submission | One scoped intent | Reservation precedes dispatch, retry keeps identity, closure requires evidence |
| delivery | One consumer and event | Validation precedes use, receipt precedes acknowledgement, duplicate admission requires equality |
| isolation | One local launch | Only synthetic and isolated configuration can start after readiness |

The initial valuation and total simultaneous assignments define each transition. A failed guard refuses the input and preserves state. Lost replies and process death leave durable state unchanged. A duplicate after commit follows Redeliver or Replay. Commit cannot be accepted again on that path.

For each model enumerate all states and event values, compare the transitions with an independent interpretation, then check generated invariant and reference proofs with the pinned BendTT kernel. Require each declared guard removal to violate the acceptance checks and the marked mutations to fail proof checking. Reject a known false proof. Keep generated proof files, tool identities and results outside the source tree.

The models assume honest classification of inputs. They do not prove transaction atomicity, the correctness of a decoder, identifier uniqueness, real isolation, cross-process recovery, timing, eventual delivery or the number of database writes. No implementation is qualified by this packet.

## Separate exercise packet

See the [exercise map](../specs/tigerlings/README.md), [lesson manifest](tigerlings.json) and [Lean lemmas](Tigerlings.lean). These have a separate proof scope and do not extend the three component models above.

## Reference projections

The component manifest also includes the [reference models](../specs/reference/README.md). Its first three entries are the original required profile. Each extra entry has separate initial values and guard removals. Run the pinned portable proof gate against the full manifest and the protected minimum. Check Reference.lean using Lean 4.34.0 with warnings treated as errors. The hosted arithmetic job also rejects a false return bound.

The LedgerUnits section of Reference.lean checks recovery of whole and fractional components after exact scale-seven encoding, conservation for matched funding and beneficiary transfers, and the bounded approval threshold. Inputs assume a valid padded fraction and matching account entries. Browser parsing, account mappings and engine outcomes need separate implementation comparisons.

### Transfer template revisions

The [catalogue contract](../specs/templates/README.md) classifies current, exact and retained definitions for one instruction. [Protected run 50684641151](https://github.com/abakuc/docs/actions/runs/50684641151) produced the 960 rows compared in Rust and through the Go Wasm interpreter. In `core/tests/template.txt` each row lists state, event, facts and result. The stage occupies the high nibble. Publication, currency of the decision, exactness and retention occupy bits zero through three. Events follow surface order. The first fact uses bit zero and the optional exactness fact uses bit one. Acceptance adds 256. The exported function rejects unreachable state encodings.

The comparisons also exercise obsolete previews, interrupted votes, altered plans and historical recovery. The model assumes the host correctly classifies input facts. It does not establish storage serialisation or independent observation.

### Package-free operation

The [platform models](../specs/platform/README.md) cover the order of registration, inspection and reconciliation, package extension and removal, and migration evidence. Each has an initial valuation and three independent guard-removal controls in the pinned manifest. The classified facts require separate host comparisons. No storage, no-write or independent assurance claim follows from a finite check alone.

The protected evaluator accepts at most 33 records and reads a fixed path.
Require **both** runs for platform changes. Run the unchanged 33-record
default manifest on the candidate. For the supplemental run use a child
commit with that file alone replaced byte for byte by
[platform-manifest.json](platform-manifest.json). Its first three records
must equal the mandatory submission, delivery and isolation records in
the default manifest. The remaining nine include the proposed settlement
contract, the proposed [PostgreSQL sender journal](../specs/postgres/README.md)
and the proposed [closure of a refused release](../specs/refusal/README.md).
Never merge this proof-only child. Verify the parent, sole changed path,
identical replacement blob, both run subjects and identical evaluator
digest before using the pair. Retain both SHAs. A supplemental result
alone gives no verdict on the candidate.

### Metered delivery and fleet credit

The [energy model](../specs/energy.allium) follows one positive synthetic
delivery through uncertain credit and matched readback. Admission combines
scope and metering checks. Dispatch requires confirmed delivery and authority.
Reconciliation requires identical terms and zero pending. The five controls
remove each guard separately. The model assumes truthful classifications and
durable intent. It cannot establish disk persistence, source authenticity,
physical delivery or atomic settlement across books.
