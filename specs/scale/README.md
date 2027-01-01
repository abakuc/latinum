# A ledger for 100 million payments, revision 2

Status: revision 1 was [approved](https://github.com/abakuc/latinum/pull/143#issuecomment-8266691592)
on 31 December 2026 for [#127](https://github.com/abakuc/latinum/issues/127),
[#128](https://github.com/abakuc/latinum/issues/128) and
[#140](https://github.com/abakuc/latinum/issues/140). Revision 2
adds [two times for each payment](#10-two-times) and corrects how a refused
request ID is kept. It was [approved](https://github.com/abakuc/latinum/pull/144#issuecomment-8266955113)
the same day. Part 1 is built, apart from the comparison in Ferenginar. Parts 2 to 5
are not. Synthetic data only. Terms: a **customer** is a tenant, and the **engine** is TigerBeetle.

## Target

One customer can make 100 million payments, and:

1. **the time for a payment does not depend on how many came before;**
2. a quick reconciliation depends only on recent activity;
3. a full reconciliation from the first entry is always possible, and can stop
   and continue;
4. one customer never waits for another.

Rules that do not change: one instruction has at most one financial effect, no
account goes below zero, a doubt is `unknown` and never a guess, and speed never
replaces a comparison.

## What is wrong today

The demonstration loads the whole journal for every payment and stops at 1,024
entries. Making that load faster, as
[proposed for #126](https://github.com/abakuc/latinum/pull/142), still keeps and
scans every entry. The engine is not the limit: in the
[measurements](https://github.com/abakuc/ferenginar/actions/runs/53043656792) it
took 0.3 ms of a payment that took 40 to 65.

## The idea

**The journal says what was asked. The engine says what happened. Neither is
read in full to make a payment.** The engine already refuses a repeated ID, an
overdrawn account and a second capture, by looking up single records. Latinum
asks it, instead of working out the same answer from a list.

## 1. Batches

The journal of a customer is a numbered row of batches. A batch holds 1 to
1,000 instructions and at most 256 KB.

| Record | Written | Holds |
| --- | --- | --- |
| Batch *n* | Before the engine is asked | The instructions in order, and the digest of batch *n − 1* |
| Result *n* | After the engine answered | One result for each instruction: the engine's time, or the reason for the refusal |
| Refusal | Before result *n*, one for each refused instruction | The instruction and its reason, found by its request ID |

So a batch costs two store writes, plus one for each refusal, whatever its
size. Today every payment costs two writes and four records.

- **Records are created once and never changed.** Batch *n + 1* cannot be
  written until result *n* is.
- **Single payments need no change.** Requests that arrive while a batch is on
  its way form the next one. Nothing waits on purpose. A quiet customer gets
  batches of one.
- **Clients may also send a batch.** Each instruction gets its own answer. One
  refusal does not affect the others, except within a linked pair.
- **No instruction may depend on another in its own batch,** such as a hold and
  its capture. A client batch that does this is invalid. A single request
  waits for the next batch. The same request ID twice is treated in the same way.

The size limit follows from the smallest store limit: a DynamoDB item can hold
[400 KB](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Constraints.html).
The engine takes 8,189 transfers in one request. Keys stay hashes, because
Firestore [advises against IDs in sequence](https://firebase.google.com/docs/firestore/best-practices).

Ledgers and accounts are registered in batches of their own. They are few, so
each also gets a record that is found by its name. Their request IDs are
separate from those of payments. Today they share one set.

## 2. One payment, step by step

| Step | Work | Grows with history? |
| --- | --- | --- |
| Is it new? | One engine lookup of all transfer IDs in the batch, and of the holds they name | No, an index lookup |
| Are the accounts known? | Remembered, or one record for each new name | No |
| Is it allowed? | Permission as today. The hourly limit from running totals of the last hour | Only with the last hour |
| Claim | Create batch *n* | No |
| Post | One engine request | No, an index lookup |
| Record | Create the refusals, then result *n* | No |

**Repeats.** Every transfer carries the digest of its instruction, its batch
number and the time it [settled](#10-two-times). If the lookup finds the transfer and the
digest agrees, the answer is the original one. If not, it is a conflict.

**Repeats of a refusal.** A refused transfer does not exist, so the lookup does
not find it. The engine remembers its ID and answers `id_already_failed`. The
host then reads the refusal record and gives the original answer, or a
conflict if the terms differ. The repeat stays in the journal and has no effect.

This works only for reasons that the engine remembers. It remembers a lack of
funds, but not in two cases: a hold that was already captured or cancelled, and
the first half of a linked pair whose second half failed. The same request ID
could then later post other terms. After such a refusal the host
therefore **uses up the ID**: it sends a transfer with that ID between two
accounts that never exist. The engine refuses it, remembers the ID and moves
nothing. This happens after the refusal record and before the result, so it is
repeated after a failure like the rest of the batch.

An overflow is not remembered either. **An amount is therefore limited to
2^96 units.** 100 million payments of that size stay far below the engine's
2^128, so an overflow cannot happen. If one is reported, the result is
`unknown`.

**Holds.** The engine decides whether a hold is still open. The answer changes
in one case: a second capture or cancellation is `refused` with the engine's
reason. Today it is a `conflict`. A reduced capture must still be smaller than
the hold, which the lookup shows.

**Reduced captures** no longer reconcile everything before they answer. The host
reads back the capture and compares every field.

**The hourly limit** counts a batch until its newest payment is one hour old, so
it can only be stricter than today, by the length of one batch.

## 3. After a failure

The only thing that can be unfinished is the last batch. The host sends exactly
the stored batch again. The engine answers `exists` for what it already did, or
repeats the refusal, and the host stores the result. A linked pair needs the
extra lookup from [#133](https://github.com/abakuc/latinum/issues/133), as today.

| The host dies | Afterwards |
| --- | --- |
| Before the batch is stored | Nothing happened. The client sends again |
| After the batch is stored | The same batch is sent again |
| After the engine answered | The same batch is sent again, with no second effect |
| After the result is stored | The client asks again and gets the original answer |

**Finding the end.** Batches have no gaps, so a search by doubling and halving
finds the last one in about 50 reads, even at 100 million batches. A lost record could
make that search stop too early. Two checks prevent it:

- the engine's newest transfer on any of the customer's ledgers must not belong to
  a later batch than the one found;
- the last seal known to the engine must not cover a later batch.

A lost batch that contained only refusals had no financial effect and leaves
nothing in the engine. Its refusal records remain, and the answers stay the same.

If either fails, the customer is `unknown` and nothing is posted.

## 4. One writer for each customer

Each customer has its own queue and its own writer, so an unknown result or a
long reconciliation stops nobody else. If two hosts serve one customer by
mistake, both try to create batch *n* and only one succeeds. The other stops and
starts again from the store. Sending the same batch twice has one effect.

Reads do not wait for the writer. They use a fixed point in the journal.

## 5. Sealed segments

A segment closes after 100,000 instructions or 10,000 batches, whichever comes
first. It is then checked and sealed in the background while payments continue.

**Checking a segment.** Read all its batches and results back from the store.
Read all transfers on the customer's ledgers in the same period from the engine,
and compare every field. Any extra, missing or different transfer is a mismatch.
Then add the movements to the totals of the previous seal and compare each
changed account with the engine's own total at that time. The engine keeps
nothing about a refusal, so each one is compared with the record under its
request ID instead.

The engine keeps past totals only for accounts created with its
[`history`](https://docs.tigerbeetle.com/reference/account/#flagshistory) flag,
so every customer account gets it. It cannot be added later.

**The seal** is a stored document with:

- the first and last batch, the digest of the last and the engine's time;
- the number of instructions, refusals and transfers;
- a digest over every result in the segment, because a batch's own digest covers
  only what was asked;
- the totals of every account, in pages of 500. A page that did not change is
  referred to by its digest and not written again;
- every open hold, in pages in the same way;
- the digest of the previous seal.

The digest of the seal goes into the engine as two linked transfers on a
reserved ledger that no customer can name. A later change to a sealed record,
page or seal therefore fails. The event bridge recognises these transfers and
does not publish them as payments.

**A mismatch stops the customer.** It never seals and never repairs. If three
segments' worth of batches or instructions are unchecked, new payments wait, so
that unchecked history cannot grow without limit.

After a restart the host checks everything since the last seal again. Payments may
go on meanwhile, so a customer that was stopped can pay until the check reaches the
difference again. The stop itself is not stored, because a record that is never
changed could not be lifted after an investigation.

*Corrected while building it:* a page holds 500 entries, not 1,000, which with the
longest names would not fit one record. The digest over the results and the
comparison of refusals were added, because a changed reason for a refusal was not
found without them.

## 6. Reconciliation

| | Quick | Full |
| --- | --- | --- |
| Covers | Everything after the last seal | Every segment from the first |
| Checks | As for a segment, up to a chosen batch. Accounts that did not move must still have their sealed totals | Every segment again, every seal, and the chain between them |
| Time depends on | Activity since the last seal, and the number of accounts | The whole history |
| Runs | On request | On a schedule, and on request. It records its place and can continue |

A quick result says `matched since seal n` and when the last full check
finished. It is never shown as a full one. A record that was changed or lost
before the last seal is found by the full check, not by the quick one.

A full check compares everything that a seal covers and must arrive at exactly the
stored text of every seal and page, whose digest the engine has. It notes its place
in the store after each seal, and trusts a note only if it names the digest of that
seal. A difference stops the customer, as for sealing. After a restart an unfinished
check continues at once, so an old difference is found again and not only at the next
scheduled check.

**Statements** continue from a position, a batch and a place in it, not from a
count. Every instruction and refusal stays listed.

## 7. Transfer IDs

The engine works [significantly faster](https://docs.tigerbeetle.com/coding/data-modeling/)
with IDs that rise over time. Today they are hashes, in random order.

If a request ID is a ULID or a UUIDv7, the first 48 bits of the transfer ID are
its time and the other 80 are a hash of the customer and the request ID.
Otherwise the whole ID is a hash of the two. The ledger and the kind are not
part of it, so one request ID on two ledgers is still a conflict. Either way a
retry gives the same ID. A wrong clock costs speed, not correctness. A collision is found, because
the digest differs. The client library makes ordered IDs in the
[form that TigerBeetle recommends](https://docs.tigerbeetle.com/coding/data-modeling/#tigerbeetle-time-based-identifiers-recommended).

**The time must be in the high bits of the number that the engine compares.** The
engine's Go client reads 16 raw bytes with the lowest first. An ID written
with its time first and passed on unchanged keeps the time in the low bits, and
its order is then no better than random.

Measure this before building it. If the gain is small, keep hashes.

## 8. Size

Lower bounds for 100 million payments, before the stores' and the engine's own
overhead:

| | Batches of 1,000 | Batches of one |
| --- | --- | --- |
| Store writes | 0.2 million | 200 million |
| Journal, at about 150 bytes an instruction | 17 GB | 40 GB |
| Engine, at 128 + 256 bytes a payment | 38 GB | 38 GB |

On Cloudflare one object holds at most
[10 GB](https://developers.cloudflare.com/durable-objects/platform/limits/), so
that profile needs a new object for every range of segments. Moving old segments
to cheaper storage is left for later.

## 9. Existing journals

This is a new format. Only synthetic data exists, so nothing is converted.

- A new journal puts a marker where the old format keeps its first entry. An
  older host cannot read it and stops, without posting.
- The new host refuses an old journal.
- Going back to an older version means a new customer or a new installation.
- The frozen subjects and their evidence do not change.

## 10. Two times

A payment often happens before the ledger hears about it: an imported history, or
a bank's notice that money moved. So there are two times, and neither replaces
the other.

| | Recorded | Settled |
| --- | --- | --- |
| Means | When this ledger wrote it | When the money moved outside, as the source says |
| Set by | The engine. Nobody can choose it | The sender, in the optional field `settledAt` |
| Order | Always rises | Any order. A later record can have settled earlier |
| Used for | Order, balances, limits, seals, reconciliation, recovery | Statements and reports by date |

- **`settledAt` is a UTC time, or only a date** if the source gave no time. A
  date is kept as a date and never shown as midnight.
- It is allowed on whatever moves money: a transfer, a linked pair, a capture and
  a reduced capture. A hold and a cancellation have none, because nothing has
  settled.
- If it is missing, the time is **not stated**. The host never fills in its own
  time, because that would be a guess.
- A time in the future is invalid. The host allows one minute for clocks and 14
  hours for a date, because a date starts earlier in some time zones.
- It is part of the instruction. The same request with another date is a
  conflict. A wrong date is corrected as a wrong amount is, with a reversal and
  a new payment.
- It is in the batch record, and on the transfer in the field that TigerBeetle
  [suggests for it](https://docs.tigerbeetle.com/coding/data-modeling/#user_data).
  The batch number moves to the 32-bit field, which has room for four billion
  batches. The place in the batch is no longer stored on the transfer, because
  the request ID already finds it.

**A bank payment** is a hold when it is sent, and a capture with the bank's
`settledAt` when the bank confirms it.

**An import** is ordinary batches with `settledAt`. The engine can also accept
[past times as its own](https://docs.tigerbeetle.com/reference/transfer/#flagsimported),
but they must rise and stay behind every payment already recorded, on all
ledgers together. That suits an empty installation and not one in use. It would also
hide when the ledger really learned of the payment.

**Reports by settlement date** give both the date and the point in the journal up
to which they were made. A payment that arrives late changes the report for
its date, but never an old seal, and the earlier report can be made again
exactly. Balances by settlement date can go below zero where the order of
arrival did not, so they are for reporting and never decide a payment. The
engine can find one exact settlement time but not a range, so these reports read
the journal. They belong to part 3.

## Tests

1. **Same decisions.** Send the stress market, the money lab and the never-minus
   suite to the old and the new host. Every answer, refusal and balance must
   agree, except the changes listed in this page.
2. **Batches change nothing.** The same instructions sent singly and in batches
   give the same balances and answers.
3. **Every failure point,** with batches of 1, 2 and 1,000, linked pairs, mixed
   refusals, and a second host at the same time.
4. **Lost and changed records:** the last, one in the middle and one before a
   seal, a page and a seal. Each must be found by the check named above.
5. **Two customers:** a crash, an unknown result and a full reconciliation for
   one while the other pays.
6. **Limits:** the hourly limit across batches, a restart and a full hour.
7. **Request IDs:** the same one again, with other terms, on another ledger, after
   a refusal and after 1,000 other batches.
8. **Two times:** a payment that settled years ago, one with only a date, a hold and
   its capture, no time, a future time, and a repeat with another time. Payments
   that arrive in another order than they settled keep the order of arrival in
   balances, limits and seals.
9. **ID order:** IDs made in later milliseconds are larger as the engine compares
   them. An ID with its bytes the wrong way round must fail this test.

Planted faults, each of which must fail a test: post before the claim, seal
with an unfinished batch, omit an open hold, skip the engine's newest transfer
when finding the end, show a quick result as full, accept a repeated ID with
other terms, forget the ID of a refused capture or linked pair, show the recorded time as the
settled one, let one refusal stop a batch, and drop a transfer that is only in the
engine.

Two finite models cover [one batch](batch.allium) and [one seal](seal.allium).
They say nothing about speed or size. They need registration and the protected
proof gate before the design is called proven.

## Proving the target

| Payments | Where | Shows |
| --- | --- | --- |
| 10,000 singly | Three replicas, each store in turn | Time for one payment over a real network |
| 1 million in batches | Three replicas, one of them stopped during the run | First and last payments take the same time, seals work, and payments go on without one replica |
| 1 million in batches | Six replicas, the primary stopped during the run | Payments go on after a new primary is elected |
| 10 million in batches | Six larger replicas, one store | The same times at ten times the size, and the disk used |
| 100 million | Six larger replicas, one store | The target itself. It needs its own approval |

Each replica has its own disposable rented machine on a private network. One more
machine holds the service, the store and the load. No runner of this public
repository is attached to them. The checks on every pull request stay on GitHub's
runners with one replica.

**Pass:** the median and the 95th percentile of the last 1% are at most 1.2 times
those of the first 1% after warming up, on the same machine, and both the quick and
the full reconciliation match. Until the last row has run, say what size was
reached and do not claim the target.

The stores are still local emulators, and every replica is in one region. The runs do
not show the speed, limits or cost of real cloud services, or the loss of a site.

## Order of work

Each part is its own change, with its own tests and evidence.

1. Batches, results and recovery, with one writer for each customer and
   `settledAt` (#140, #128). The ordinary read on gcp from #142 joins this part.
2. Seals and segments, and the end of the 1,024 limit (#127).
3. Quick and full reconciliation, and statements by position.
4. The client library and ordered IDs, if they are worth it.
5. The runs up to 10 million, and then 100 million.

The rest of #142 is dropped, because no payment loads the journal any more.

## Choices for the owner

1. **A second capture is `refused`, not a `conflict`.** The alternative is an
   index of open holds in the store, with one more write for every hold and
   every resolution.
2. **Amounts up to 2^96 units.** With seven decimal places that is about 7.9 ×
   10^21 pounds. The alternative is a stored index of every request.
3. **A reduced capture reads back only itself.** A full reconciliation cannot
   be part of a payment at this size.
4. **A quick reconciliation relies on the last seal.** It says so in its
   result, and the full one stays available. How often the full one runs can be
   decided with the measurements.
5. **The new format does not read old journals.** Converting them would be
   extra code for data that is only synthetic.
6. **The run of 100 million needs more disk than the present runners are sure to
   have.** No paid machine is used without a separate decision. Parts 1 to 4 do
   not depend on it. *Decided on 1 January 2027:* rented machines for the runs up to
   10 million, within a cost limit. The run of 100 million still needs its own
   decision.

New in revision 2:

7. **A payment has a settled time beside the recorded one.** Without it, an
   import or a bank notice would appear to have happened when it was recorded.
8. **Balances, limits and seals use the recorded time only.** The alternative
   would let a late notice change a decision that was already made.
9. **A missing settled time stays missing.** The alternative, to copy the
   recorded time, cannot be told apart from a real one later.
