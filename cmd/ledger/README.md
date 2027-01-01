# Headless financial comparison

This synthetic host runs on a private Unix socket in a disposable provider
profile. Build with `go build ./cmd/ledger`. It needs the local immutable
profile store on loopback port 8888 and an isolated development TigerBeetle
replica with cluster ID 7001. No client receives engine access. Never point
it at a shared network or real funds. Use a dedicated OS user and a fresh
private directory for each start.

Run `ledger PRIVATE_DIRECTORY REPLICA_PORT`. The operator supplies a mode
0700 directory and an access.json array of grants. Each grant has a tenant
and a distinct secret token of 32–64 letters, digits, hyphens or underscores.
Generate tokens privately. Every grant may read that tenant. The optional
boolean register and transfer permissions default to false. Reload access
by restarting the process. This bounded comparison has no live revocation,
enterprise identity, four-eyes review or spending-limit engine.

Use Authorization with a Bearer token. For example, submit these JSON bodies
to POST /ledgers, POST /accounts twice and POST /transfers respectively.

```jsonl
{"kind":"ledger","requestId":"L","ledger":80001,"asset":"XAU"}
{"kind":"account","requestId":"A","ledger":80001,"account":"a","normal":"debit"}
{"kind":"account","requestId":"B","ledger":80001,"account":"b","normal":"credit"}
{"kind":"reserve","requestId":"R","ledger":80001,"debit":"a","credit":"b","amount":"7"}
{"kind":"post","requestId":"P","ledger":80001,"pendingId":"R"}
```

Use transfer for immediate posting or void to cancel a reservation in full.
Amounts are positive integer strings at scale seven. No automatic funding
occurs. IDs below 65536 are reserved. An amount has at most 29 digits and is at
most 2^96. Each tenant has its own queue and never waits for another. A second
host on the same store stops at the first batch that both try to write.

GET /ledgers lists definitions. GET /accounts?ledger=80001 and
GET /reconciliation?ledger=80001 compare every transfer and account with the
engine, from the first batch to the last finished one. Payments may continue
meanwhile. A discrepancy returns 409. Incomplete evidence returns 503. After an
unknown answer the host itself finishes the stored batch, by sending exactly
the same again. Send the same instruction with the same requestId to learn its
outcome. Repeating a confirmed instruction returns its original terms. An
unexpected engine answer requires operator investigation and can stall the
tenant. There is no automatic skip, repair or replacement transfer.

### Batches, settled dates and statements

The journal follows [the scale design](../../specs/scale/README.md).

- An instruction that moves money may carry `settledAt`: a UTC time such as
  `2026-12-30T16:00:00Z`, or only a date. It says when the money moved outside.
  If it is missing, nothing is assumed.
- POST /batches takes `{"entries":[...]}` with up to 1,000 instructions that move
  money, and answers each one: `ok`, `refused`, `conflict`, `denied`, `invalid`
  or `unknown`. None may depend on another in the same batch.
- GET /statements?ledger=80001&batch=0&place=0&to=0 lists lines with both times,
  `recordedAt` and `settledAt`. Continue from `next` with the returned `to` until
  `complete` is true. GET /refusals takes the same form. A page can be empty
  although more follow. The form with offset and end counts lines from the first
  one, and becomes slower as the journal grows.
- A second capture or cancellation is `refused`.

### Seals

In the background the host compares each finished batch with the engine again. After
100,000 instructions or 10,000 batches it also compares the totals, and seals that
part of the journal: a stored document with every total and open hold, whose digest
goes into the engine on the reserved ledger 1. If anything differs, the host logs
it, seals nothing more and answers every later write of that tenant with 503. Reads
still work, and nothing is repaired.

### Quick and full checks

| Request | Compares |
| --- | --- |
| GET /reconciliation?ledger=80001 | One ledger from the first batch. Its time grows with the journal. It does not look at seals |
| GET /reconciliation?ledger=80001&since=seal | One ledger since the last seal, and every account with its sealed total plus what moved |
| POST /checks | Every ledger from the first batch, every seal and the chain between them, in the background |

- A quick answer says `matched since seal 12`, never only `matched`, and `lastFull`
  says when a full check last finished. Damage before the seal is found by a full
  check only.
- GET /checks shows whether a check is running, its place and its result. POST needs
  a credential that may register ledgers. Both need one that is not limited to one
  ledger.
- A full check notes its place after every seal, and the next one continues there.
  `POST /checks?from=first` ignores the note. The note is not evidence: somebody who
  can change the store can change it too.
- The host starts a full check when the last one finished more than 24 hours ago, or
  24 hours after it first served the tenant. It does this only for tenants it has
  served since it started.
- A difference found by a full check stops the tenant's payments and sealing, as
  above. The stop is not stored. After a restart the host continues an unfinished
  check at once, and payments may go on until it reaches the difference again.

The engine must accept requests of 1 MB. A development replica needs
`--experimental --limit-request=1MiB`. The host refuses to start a tenant on one
that takes less.

**A journal of an earlier build is refused, and an earlier build stops at a
journal of this one.** Nothing is converted. Start a new installation. The
earlier host remains in the `entries_*_test.go` files as the reference for the
comparison and is not built into the service.

### No account in minus

An account's normal side is a limit. A credit-normal account never has more
debits, posted and held, than credits posted. A debit-normal account never
has more credits, posted and held, than debits posted. The engine enforces
this for every account, and reconciliation checks it again from the engine's
totals. Issue funds by debiting a debit-normal account and crediting a
credit-normal one. There is no option to turn the rule off.

An instruction that breaks the rule gets 409
`"refused"`. Nothing is posted or held and the tenant can continue. The answer
is final. The same instruction gets it again, and changed terms under its
requestId conflict. A new attempt needs a new requestId.
GET /refusals?ledger=80001&offset=0&end=0 lists refused instructions with the
engine's codes, and pages like GET /statements, which leaves them out.

The rules are in [the specification](../../specs/limits/README.md).

The connected comparison in [profile.sh](../../local/profile.sh) builds
from a directory with only the Go module files, cmd/ledger and internal/batch, exercises
the handler against the provider and an isolated replica, and starts a
fresh process to read the same records. The tests cover full reservation
resolution and one reduced capture. Atomic groups, expiry, hot configuration
changes, missing storage recovery and independent observation are outside
this profile. Keep release qualification separate.

### Reduced capture in the synthetic comparison

For a single, still pending reservation use POST /transfers with kind
partial, a new requestId, the same ledger, pendingId and an amount in whole
scale-seven units. For example, after reserving 70 units under H, submit

```json
{"kind":"partial","ledger":80001,"requestId":"P41","pendingId":"H","amount":"41"}
```

This posts 41 and consumes the entire hold. The remaining 29 are released.
The amount must be positive and strictly below the hold. Use post for the
full amount. A second resolution is refused. A lost answer can produce 503 after a
posting. Retry only the exact original instruction. The connected comparison
loses every call of a batch in turn, before and after it took effect, and
finishes with a new host. These observations use the test runner's own
authority and confer no independent qualification.

### Scope a disposable grant

A grant may include a `scope` object such as
`{"ledger":81001,"asset":"KWH","scale":7}`. It restricts registration,
subsequent writes, listing and statement access to that definition. Omission
preserves the original tenant-wide behaviour. Explicit null, unsupported scale
and invalid definitions fail startup. The [EV-01 comparison](../../specs/energy.md)
uses two distinct scoped grants in the same private tenant. The headless
service continues to accept only scale seven.

## Recovering a linked pair

If the host stops after the engine accepted a pair and before the result is
stored, send the same instruction again. The engine then answers `exists` for
the first half and `linked_event_failed` for the second, which alone does not
show that both exist. The host reads both back and records the result only if
every field is as sent. Otherwise the outcome stays unknown. It never sends a
replacement or half a pair.
