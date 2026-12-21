# Operation without a business package

The [domain boundary](../../contracts/domain-boundary.md) defines ownership. These finite models describe admission to a successful result. They assume truthful host facts. A refused transition preserves the prior state. No caller supplies these facts. The existing [registration](../registration/README.md), [template](../templates/README.md) and recovery obligations still apply.

## Neutral host · #60

One [neutral](neutral.allium) session inspects one confirmed financial boundary. The host must work with no package files or embedded resolver. Tenant membership and policy come from verified server configuration. Each ledger has one immutable tenant, numeric identity, asset and scale. Historical IDs remain reserved. New assets use scale seven and exact unsigned whole-unit strings. All chart entries are explicit. An account group is a label, a transfer group is a correlation, and only a validated atomic instruction authorises linked execution. A reservation contributes to pending totals. Settling or voiding it consumes the outstanding amount exactly once. Balances derive from confirmed transfer events. A membership change or business edge cannot move funds.

- Register requires an authorised, exact, durably bound ledger identity. The initial chart is empty. No financial engine call, opening amount, seed, spending permission or default account is implied. A retry must match the original key and contents. Distinct keys cannot adopt an existing identity.
- Inspect requires current read authority, a complete stable registry and journal, and exactly one authoritative row for each registered account, with matching ledger, identity, flags, code and creation evidence. Include posted and pending debits and credits separately. An empty ledger requires positive evidence of an empty scope. Missing pages, concurrent changes, outstanding unknown writes or unavailable readers produce unknown.
- Reconcile requires current authority and exact agreement with independent ledger reads at the observed boundary. Compare every account and both sides of every total. A discrepancy is a mismatch even if net totals cancel. No read or retry may create an account, send a transfer, fund the ledger, change the journal or acknowledge an event. Never infer a successful reconciliation from a cache or from missing data.

The local host may use a private operator-owned endpoint with provisioned identities. Restrict transport to the disposable profile. Keep GET /ledgers, POST /ledgers, explicit account registration, GET /accounts and GET /reconciliation versionless. Derive scope and authority independently of request content. No direct client credentials for the financial engine. A legacy sandbox is an explicitly selected separate application.

## Business packages · #61

One [domain](domain.allium) session covers a package selected for use and later removed. An unused package can be discarded without extending anything. Install requires an authorised binding to a confirmed tenant, ledger, reviewed package name, immutable version and exact content digest. Refuse duplicate or unknown fields, executable content, unsupported types and dangling definitions. Support empty, flat and graph structures. Validate both ends of each edge, cardinalities and attributes under the same tenant. An account template proposes an address and never grants posting authority.

Extend requires current scope, unchanged digest and enforcement of the intersection of platform permissions and package restrictions. Views, labels and graph links confer no authority. A changed package invalidates outstanding previews and votes. Keep approved releases and retained original definitions intact. Remove requires evidence that financial history and exportable mapping history survive. Disable new use. If recovery needs an unavailable definition, block it and retain raw financial reads. Only allow bounded declarative values with no script, network or filesystem capabilities.

## Source migration · #62

One [migration](migration.allium) session compares a frozen source snapshot and two separately versioned mappings. Use synthetic input first. Pin requires an immutable source digest, financial mapping digest and either a separate business mapping digest or explicit omission. Preserve account identities, assets, source references, order, exact precision, linkage, reservations and original resolutions. Refuse balances as financial input. Quarantine unsupported, incomplete or inexact history. A repeated source ID with different contents conflicts.

Compare requires conservation per asset and exact per-account and per-event correspondence. Independently report business identifiers, bindings, edges, cardinalities and unmapped references. An omitted mapping has no business verdict. Changing only business meaning must leave financial records identical. A failed mapping cannot be silently omitted. Attest requires a matching independently controlled observation of every requested result over the same source and mappings. Local comparison alone cannot attest, import live data or approve a release.

## Conformance and limits

For each surface, check every yes and no input at every finite valuation, including out-of-order calls. Remove each positive guard separately. Exercise the following cases against implementations before claiming coverage.

| Subject | Positive comparison | Required controls |
| --- | --- | --- |
| Neutral | Empty ledger, explicit account, separate transfer and reservation, restart, exact readback | Foreign tenant, changed key, omitted row, offsetting discrepancies, pending mismatch, concurrent revision, reader outage, counting writer |
| Package | Escrow and marketplace independently, flat and many-to-many graphs, retained records after removal | Wrong digest, foreign edge, extra grant, missing resolver, stale approval, invalid reference |
| Migration | Replay with the same mapping and with only labels or edges changed | Duplicate conflict, inexact amount, missing posting, orphaned edge, mismatched receipt, interrupted replay |

The models cover ordered evidence requirements. They cannot prove that configurations are authentic, storage is durable, a comparison is complete, a read has no side effects or an observer is independent. Record each implementation comparison separately.

## Continuation checks

These three additional sessions bind to one attempt each. Each requires
the preceding stage and a positive input at the next step. A failed check
cannot advance a session. Revalidation begins a fresh attempt. The host
owns the facts and must discard stale sessions. These models check decision
order. The comparisons below check concrete inputs and effects.

### [Composer](composer.allium) · #67

Validate requires acceptable local input. Display amount errors separately
from changes to ledger evidence. A background refresh cannot erase an
amount error. Review requires current scope and ledger facts. An unchanged
delayed read cannot restore a superseded preview. A changed revision,
lost evidence or new evidence invalidates a preview and preserves a visible
warning until the operator reviews fresh data or leaves the drawer.
Dispatch requires unchanged context and valid inputs at the point of use.
No network instruction on invalid input or during stale review. The server
must still authorise every instruction. Exercise an invalid edit followed
by a change and by an unchanged refresh. Verify simultaneous messages,
disabled stale actions, fresh review, no submission and the original
connected assertion on all three profiles.

### [Catalogue recovery](restore.allium) · #61

Recover requires a complete immutable sequence of retained revisions,
including removals, matched to the trusted store head. Reject gaps, altered
bytes, missing definitions and stale generation on restart. Authorise
requires a current grant and the intersection of business and platform
restrictions. A vote binds the exact selection and instruction. Replacing
or removing the selection invalidates an uncommitted vote. Preserve the
definition for committed recovery without allowing a new instruction.
Project only validated, same-scope data with fixed presentation operations
and inert labels. Generate navigation, workflow proposals, report counts
and a graph from the same definition for web, desktop and text clients.
Never include credentials or accept executable content. Test both examples
across restart, replacement, removal, loss of a resolver and cross-tenant
requests. These actions have no financial writer.

### [Migration replay](replay.allium) · #62

Decode requires bounded, unambiguous input in the supported synthetic
source format. Reject unknown or duplicate fields, balance inputs, missing
history, inexact units and unsupported semantics. Stage requires exact
source and mapping pins, valid relationships and complete deterministic
financial replay. A requested but invalid business mapping blocks publication.
Commit requires complete durable readback of the staged synthetic output
under the same source identity. An interrupted stage has no published
result. An identical retry recovers one result. A changed snapshot under
the same identity conflicts. Changing only the business mapping must leave
the financial result unchanged. Test cancellation, restart, corrupted
output, repeated imports, altered financial history and orphan edges.
Report separate comparison outcomes under the same pins. No live import,
external attestation, independent approval or ledger writes follow from
local success.
