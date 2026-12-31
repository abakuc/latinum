# Reading the journal together, revision 1

**Replaced.** The service now uses the journal of [the scale design](../scale/README.md).
This page describes the earlier host, which remains only as a test reference.

Status: the owner
[approved](https://github.com/abakuc/latinum/pull/137#issuecomment-8264397826)
revision 1 on 31 December 2026 for
[#125](https://github.com/abakuc/latinum/issues/125), the first part of
[speed and scale](https://github.com/abakuc/latinum/issues/129). Building it
found two mistakes in the table of bad reads. The corrected rows are marked, and
the owner [approved](https://github.com/abakuc/latinum/pull/139#issuecomment-8264767250)
them the same day. Synthetic data only.

## The rule

**Read several records at once and compare exactly what is compared today.** A
bad read makes the journal `unknown`. It never makes it shorter.

## Problem

Each instruction has four records: its slot, its intent, its identity and its
result. The host reads them one after another, so 1000 instructions take about
4000 reads. Reconciliation loads the journal twice, to show that nothing
changed meanwhile, which makes about 8000.

In the [benchmark](https://github.com/abakuc/ferenginar/actions/runs/52997832327),
one reconciliation of 1000 entries took 7.4 to 8.1 seconds on aws, 11.3 to 11.5
on cloudflare and 27.9 to 29.0 on gcp.

## How it reads

1. **Slots, in groups.** Read one slot, then the next 2, 4, 8, 16 and from then
   on 32 at a time. Slots already in memory do not count. A payment that finds
   the rest of the journal in memory therefore still reads one empty slot, as
   today.
2. **Then the other three records** of every entry in that group.
3. **Check in order.** When a group is complete, check its entries one by one
   in slot order, with today's checks. The order in which replies arrive has no
   effect.

At most 16 reads are in progress at any time. Each keeps its limit of 2
seconds and none is retried. The store and its records do not change.

## What a bad read means

| Read | Result |
| --- | --- |
| Error, timeout or malformed reply | `unknown`. Cancel the other reads |
| Empty slot with only empty slots after it in the group | The end of the journal |
| Empty slot with an entry after it | `unknown`. Today this is not noticed |
| **Corrected:** empty slot that is the last in its group | Read one slot more. If that holds an entry, `unknown` |
| Missing or different intent or identity | `unknown` |
| Missing result on the last entry | An unfinished instruction, as today. Only the identical one can continue |
| Missing result with an entry after it | `unknown`, and nothing can continue. Today this is not noticed |
| **Corrected:** reply that belongs to another record | `unknown` if the entry no longer matches its keys, or if payments are out of the engine's time order. A result borrowed from a refused neighbour is well formed, so the load accepts it, as today. The comparison with the engine then reports a `mismatch` |
| An entry in slot 1024 | `unknown`, as today |

## What stays the same

- All four records of every entry are read and compared.
- Reconciliation empties the memory and loads the whole journal twice. The
  second load starts only after the first has finished and both engine reads
  agree.
- Both engine reads and the comparison of every row, total and flag.
- One request at a time, and the limit of 1024 entries.
- No remembered total or checkpoint. Those belong to
  [#127](https://github.com/abakuc/latinum/issues/127).

## Tests

A test store gives each fault below at the first, a middle and the last
position of a group. Each must end as the table says: failed read, empty slot
before an entry, missing or changed intent, identity or result, replies in
reverse order, two replies swapped, and a record that changes between the two
loads. Replies in reverse order must succeed with the same rows as the present
code. The rest must not.

Also compare the new reader with the present one on random valid journals of 0
to 1024 entries, and run the tests with the race detector.

Planted faults, each of which must fail a test: treat a failed read as empty,
stop at an empty slot without looking at the rest of its group, keep replies in
arrival order, skip the second load, and use the memory for the second load.

The [finite model](reads.allium) covers one load: a journal is known only if
every read succeeded, it ends without a gap and every record agrees. It says
nothing about speed or about how reads overlap. It needs registration and the
protected proof gate before the change is called proven.

## Measuring

Run the `plain` benchmark before and after, on the same runner type with the
same plan, three times on each profile. Report every profile, including one
that does not improve. Count only runs that reconciled.

The gain may differ a lot. The cloudflare profile has one object that handles
every read, and the gcp profile runs a transaction for each. No target is set,
and times on local emulators say nothing about real cloud services.

## Choices for the owner

1. **Read single records at the same time.** The alternative is a new store
   request that returns many records at once. It would need fewer requests, but
   each of the four stores would need its own version. DynamoDB, for one, may
   return only part of a batch, which adds a new way to miss a record. It is
   worth considering later if this gains too little.
2. **At most 16 reads.** A higher number may be faster but makes a timeout more
   likely on a busy store. Changing it later needs a benchmark.
