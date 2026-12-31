# Keeping the checked journal between instructions, revision 1

Status: proposed for [#126](https://github.com/abakuc/latinum/issues/126), the
second part of [speed and scale](https://github.com/abakuc/latinum/issues/129).
Nothing is built before the owner approves it. Synthetic data only.

## The rule

**Check each entry once for as long as the host is sure of it.** Any doubt
throws everything away and the next instruction reads the whole journal again.
Reconciliation never uses what was kept.

## Problem

One payment loads the journal twice: once to decide whether it is allowed and
once to carry it out. The records come from memory, but each load derives
four keys for every entry again and checks every entry against all earlier ones
again.

A [trial build](https://github.com/abakuc/ferenginar/actions/runs/53043656792)
timed each step on local emulators. These are medians in milliseconds, for
about 150 payments at each length over three runs.

| Step | aws, 100 | aws, 950 | cloudflare, 100 | cloudflare, 950 | gcp, 100 | gcp, 950 |
| --- | --- | --- | --- | --- | --- | --- |
| Load to decide | 8.5 | 20.7 | 6.4 | 18.8 | 15.3 | 27.1 |
| Load to carry out | 3.2 | 16.2 | 2.1 | 13.7 | 5.0 | 16.9 |
| Token and permission | 4.8 | 6.0 | 3.6 | 4.7 | 3.3 | 4.6 |
| Look for an earlier use of the ID | 1.4 | 1.3 | 1.1 | 1.6 | 3.9 | 3.8 |
| Store the instruction | 1.8 | 1.5 | 1.6 | 1.6 | 7.7 | 7.5 |
| TigerBeetle | 0.4 | 0.3 | 0.3 | 0.3 | 0.3 | 0.3 |
| Store the result | 1.6 | 1.3 | 1.5 | 1.5 | 4.1 | 4.0 |

The two loads account for almost all of the growth, 24 to 25 ms. Nothing else grows by
more than about 1.5 ms.

The same trial timed one lookup on gcp, 200 times in each run. In a transaction,
as today, it takes 4.1 to 4.2 ms. As an ordinary read it takes 2.2 ms. Sixteen
together take 14 to 15 ms and 6 to 7 ms.

## Part 1: keep the checked entries

The host keeps, for each tenant, the list of entries that passed every check,
with their results. A load then starts after the last kept entry.

| Question | Answer |
| --- | --- |
| What is kept? | Finished entries only, in slot order, with their results |
| Who may add to it? | Only a load, after reading all four records of the entry back from the store and passing today's checks. Carrying out an instruction never adds its own entry |
| What does every load still read? | The next slot, and all four records of every entry that is not kept |
| Who may change a kept entry? | Nobody. A caller gets a list that it cannot extend or alter in place |

**When it is thrown away,** together with the remembered records of the store:

- the host restarts, because it is only in memory;
- a load ends in anything but a complete journal, including an unfinished last
  instruction;
- a store write or an engine call has an unknown outcome;
- a reconciliation starts;
- any comparison with the engine, including an account reading and a reduced
  capture, begins its second load, as today.

The next load then reads every record from the store. At 1000 entries that took
two to three seconds in the trial, so the first instruction after a failure is
slow. That is the price of not guessing.

**Why no comparison is lost.** Today the repeated checks run on records that
the host already remembers, so they compare the same bytes with each other
again. They do not read the store. Every check against the store or the engine
stays where it is.

## Part 2: ordinary reads on gcp

The gcp store runs a transaction for every lookup. Use an ordinary document
read instead. Google states that Firestore reads are
[strongly consistent by default](https://firebase.google.com/docs/firestore/understand-reads-writes-scale):
they return everything committed before the read started. DynamoDB already uses a
consistent read of the same kind.

Every write keeps its transaction, including the reads inside it. An ordinary
read can miss a write that is still in progress, for example one that the host
gave up on after two seconds. The write itself remains the only decision: it
claims the instruction, its identity and its slot together or not at all.

## What stays the same

- Every answer, refusal, conflict and hourly limit decision.
- The order of steps, one request at a time, and the limit of 1024 entries.
- The journal format, all store records and the frozen M3 inputs.
- Both full loads, both engine reads and the full comparison of a
  reconciliation, as [approved for reading](../reads/README.md).
- A reduced capture still reconciles in full before it answers.
- The host without the packaged service keeps nothing between loads, as today.

## Tests

1. **Same answers.** Run the stress market and the never-minus suite against
   the present loader and the new one, with the same instructions. Every answer
   and every stored record must be equal.
2. **Doubt.** Fail each store call and each engine call in turn, at 1, 33 and
   1000 entries. Afterwards the next load must read every record from the store.
3. **Changed store.** Change a kept record in the store. The next
   reconciliation must not answer `matched`.
4. **Two tenants.** One tenant's entries never appear for another, and one
   tenant's failure does not leave the other with a wrong list.
5. **No shared list.** Extending or changing a returned list must not change what
   is kept. Run everything with the race detector.
6. **gcp reads.** Run the existing store comparison and the connected tests on
   the changed adapter.

Planted faults, each of which must fail a test: keep an unfinished entry, keep
an entry without reading it back, keep the list after a failed read, after an
unknown engine answer or during a reconciliation, share a list between tenants,
and skip the next slot.

The [finite model](kept.allium) covers one tenant's list: an instruction is
carried out only on a list whose entries were read back and checked, and doubt
always empties it. It says nothing about speed. It needs registration and the
protected proof gate before the change is called proven.

## Measuring

One job runs the `plain` benchmark on both versions in turn, on the same machine, three
times each, on every profile. Compare the first and last 100 answers and the
reconciliation times. Report a profile that does not improve. Count only runs
that reconciled.

Earlier comparisons used separate machines of the same type. The same job can
also run the version from before
[#139](https://github.com/abakuc/latinum/pull/139), which settles the open
point on [#125](https://github.com/abakuc/latinum/issues/125).

If the growth disappears, the last 100 answers should take about as long as the
first 100. That is an expectation, not a target. Times on local emulators say
nothing about real cloud services.

## Choices for the owner

1. **Keep both loads for one payment.** With the list kept, the second costs one
   read, about 1 ms on aws and 2 on gcp. Passing the first list along would
   save that, but the second read checks again that the slot is free.
2. **Keep the full reconciliation of a reduced capture.** It makes that one
   instruction slow, two to three seconds at 1000 entries. Removing it changes
   what a successful answer means, so it should be its own decision, best taken
   with checkpoints in [#127](https://github.com/abakuc/latinum/issues/127).
3. **Throw everything away on any doubt.** Keeping the entries before the
   doubtful one would make recovery faster, but it needs an argument for each
   kind of failure. The simple rule needs none.
