# Ledger recovery demonstration, revision 1

Status: [approved](https://github.com/abakuc/latinum/pull/130#issuecomment-8260719118)
by the owner on 31 December 2026 for
[#118](https://github.com/abakuc/latinum/issues/118). Not yet run. It changes
no gate, no product code and no frozen [M3 input](m3.md).

## Why a new candidate

The M3 evidence covers sources frozen before 31 December 2026. Since then every account is
[kept out of minus](../specs/limits/README.md), an engine refusal is a final
answer, and the engine is TigerBeetle 0.18.2. The M3 profile says that later
changes need their own evidence, so this adds a subject beside the first
two. It replaces neither and inherits nothing from them.

| Subject | Commit | Tree | Role |
| --- | --- | --- | --- |
| Original | `9361b961991306ef1d0b86d860b81d23bf634578` | `40444a7af97838e455ee6e0b04c49815e1616bb0` | Frozen, unchanged |
| Repair | `fb512c94a36064b493fe7c2faa13894c8e2f78eb` | `27c6e9b83cdc558778562381c1e5c49cc79ae4e5` | Frozen, unchanged |
| First demonstration | `bc3bb589c5d4c03a61a34f1b14fc2dea1f109cdb` | `22ac2e39d18356cbe312ec2935d36c43e744810d` | Failed Part B, replaced |
| Demonstration | `cbc7ba4515e43a5285de490363cfb96bcc572288` | `1d6d51738d2a6e853cc2e48714112886c5146520` | Current |

A failure is kept and reported. A fix makes a new subject with a new commit,
and both parts run again.

The first demonstration subject [failed Part
B](https://github.com/abakuc/holodeck/actions/runs/53010242438) on every
profile. A linked pair could not recover when the host died after the engine
answered and before the result was stored
([#133](https://github.com/abakuc/latinum/issues/133)). The current subject has
the fix.

## Claim

One instruction has at most one financial effect, whatever fails while it is
being carried out. Afterwards the records agree with the engine, or the ledger
says that it does not know.

## Part A: payment and event recovery

Run the nine M3 schedules on aws, cloudflare and gcp against the demonstration
subject, 27 cells. Use the Holodeck driver, [fault
schedule](../conformance/rig.md) and time limits that ran the repair. Part A
shows recovery of one payment through sending, change events and the
projection. Its program is `cmd/demo`.

One part of the test must change first. Holodeck's ledger reader creates the
accounts for most cells and compares every account field exactly. It knows only
accounts without the protection flag. A [trial
run](https://github.com/abakuc/holodeck/actions/runs/53002304719) showed two
consequences: it refuses the demonstration subject whenever `cmd/demo` creates
its own accounts, and the cells that pass use unprotected accounts, so they
do not test the rule.

The reader therefore gets a second, explicit mode. This changes the evaluator,
so it is a separate Holodeck pull request with its own review.

- For the demonstration subject it creates all three accounts with the flag for
  their side, and requires exactly those flags on every read.
- For the frozen subjects it does what it does today and requires no flags.
- The test plan names the mode. The reader never works it out from what it sees,
  and an account in the wrong mode fails the cell.
- No other comparison changes. The repair runs again with the new reader and
  must give the same results as before.

Both existing faulty builds, the early acknowledgement and the omitted commit,
must still be caught. They run on aws only, as today.

## Part B: the full life of an instruction

Part A never holds, captures or cancels funds, and never uses the ledger host.
Part B runs the real `cmd/ledger` program with the real engine and each
profile's store. The driver sits in Holodeck, outside the candidate. It relays
the host's store requests, so it can stop the host at an exact step without
changing it.

Kill the host process at each step, then start a new one.

| Step | State when the host dies |
| --- | --- |
| claim-held | The store has not received the instruction |
| claim-stored | The instruction is stored, the engine has not been asked |
| result-held | The engine has answered, the result is not stored |
| result-stored | The result is stored, the client has no answer |

Do this for each of seven instructions: transfer, linked pair, hold, full
capture, reduced capture, cancellation, and a transfer the account cannot
afford. That is 28 cells for each profile and 84 in all, each with its own
tenant and ledger.

In every cell the driver reads the engine directly, without the host, before
the kill, after the restart and at the end. It requires all of these.

1. After claim-held, the restarted ledger reconciles and has no trace of the
   instruction. After claim-stored and result-held, reconciliation answers
   `unknown` until the instruction is sent again. After result-stored it
   reconciles at once.
2. Two identical retries sent together get the same final answer. The same
   request ID with a changed amount, or a changed hold for a capture or
   cancellation, is a conflict.
3. The engine holds exactly the expected transfers for that instruction: one,
   two for a linked pair, none for the unaffordable transfer.
4. Posted and held amounts equal figures the driver worked out beforehand. No
   account is in minus.
5. Reconciliation matches, and lists the instruction once, under statements or
   under refusals.

For each profile, also stop the engine during a transfer, restart it and
retry. An unavailable engine must never appear as a refusal.

### Faulty builds that must be caught

Build each from the subject with one change. The run must fail for the stated
reason. A build or setup error does not count.

| Change | Must fail because |
| --- | --- |
| Use a new engine ID on each attempt | The engine holds two transfers after result-held |
| Store the result before asking the engine | A stored result has no transfer in the engine |
| Create accounts without the protection flag | The unaffordable transfer has an effect |

## Record

Keep one read-only archive for each attempt outside Git, as the
[release contract](release.md) requires. It holds the commit and tree, digests
of every program, image and input, the driver commit, the raw engine and store
readings, each cell's result, the faulty builds' failures, and proof that every
container, volume and network was removed. Failed and cancelled attempts stay
in the record. Publish the archive digest and a summary on #118.

A cell with a missing reading or incomplete cleanup is **unknown**, not a pass.

## What it will not show

- Independent review. The same person wrote the product and the driver, so the
  results are self-reviewed. That criterion in #118 stays open, and so does the
  dependency on [#97](https://github.com/abakuc/latinum/issues/97).
- Real cloud services. All three profiles are local emulators, with one engine
  replica in development mode.
- One program doing everything. Change events are shown with `cmd/demo` and
  the full life of an instruction with `cmd/ledger`.
- Matched original and repair runs, which belong to
  [holodeck#142](https://github.com/abakuc/holodeck/issues/142).
- Volume, which belongs to
  [#129](https://github.com/abakuc/latinum/issues/129).

It uses synthetic data only: no production credentials, real money, paid
capacity or release decision.

## Order of work

1. Approve this page.
2. Add the reader's second mode in Holodeck and run the repair again.
3. Build the Part B driver and faulty builds in Holodeck, with its own tests.
4. Run both parts, then record the results on #118.
