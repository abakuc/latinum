# Financial core and customer domains

## Source review

Baseline [a9dda35](https://github.com/abakuc/latinum/tree/a9dda35ab964ee2c51afe43835134ebfbd3cc72a), 21 December 2026. This review covers first-party source, executable models and public contracts. It makes no claim about a deployed environment.

| Check | Finding at the baseline | Treatment |
| --- | --- | --- |
| Business hierarchy | No Project or Deal entity or mandatory organisation hierarchy found. The workspace name is a display label. The synthetic registry hardcodes two tenant keys, currency-derived scopes and limits. | Preserve those keys for recovery. Separate future tenant and asset registries from the business graph. |
| Chart and policy | [The book](https://github.com/abakuc/latinum/blob/a9dda35ab964ee2c51afe43835134ebfbd3cc72a/internal/book/plan.go#L54-L87) prepended funding, escrow and beneficiary. Payments always debited escrow. Refunds and reversals credited it. Every touched account had to be credit-normal. | Extract those rules into [escrow](../domains/escrow/plan.go). The shared book now supports an empty chart and verifies positive whole amounts, scoped identities, limits and distinct matched endpoints independently. |
| Storage | [Account construction](../cmd/sandbox/ledger.go) uses code 1 for all account roles. The meaning is encoded in positional IDs, flags and the chart. Transfer codes distinguish seed, quick and linked paths. | Preserve the historical encoding and deterministic transfer keys. Business types must never be assigned TigerBeetle codes. |
| Registration and reconciliation | [Registration](../cmd/sandbox/registration_api.go) still provisions the three historical accounts in the connected profile. [Reconciliation](../cmd/sandbox/report.go) ensures a real synthetic funding transfer and also dispatches approved legs before comparing balances. | Keep that behaviour confined to the sandbox. A general reconciler must be read-only. Registration has no opening amount. Funding always needs a separate transfer. |
| HTTP | [Sandbox routes](openapi/sandbox.yaml) use generic names. GET /ledger requires funding, available and received. The [simulation handler](../comparison/server.mjs) selects escrow as source. | Preserve old response shapes for existing clients. Plan a neutral account and posting projection plus an optional domain summary. |
| Presentation | [Elm](../comparison/ui/Workspace.elm) fixes navigation and an escrow metric. [The web application](../comparison/app.js) selects endpoints and builds refund instructions. Desktop reuses that experience. [Terminal](../cmd/terminal/main.go) and [workstation](../apps/workstation/src/main.zig) also assume specific labels or legs. | Keep the demo recognisable. Future menus and reports use authorised projections. A graph explorer consumes tenant-filtered relationships. A hidden menu never grants or revokes permission. |
| Proof scope | No escrow, beneficiary, funding, project or deal identifier in the 45 tracked Allium files. [Plan](../specs/plan.allium) assumes valid host classification. [Reference.lean](../proofs/Reference.lean) illustrates a two-transfer funding example. [M3](m3.md) freezes a particular workload. | Reuse the general obligations. Keep the example, historical amounts and package comparisons scoped to the reference journey. No reclassification of a scenario as universal proof. |

## Vocabulary and ownership

| Terms | Meaning |
| --- | --- |
| Tenant, ledger, asset | Security boundary, accounting boundary and unit of value. The host authorises these independently of business relationships. |
| Account, account group, balance | A typed position, an optional logical grouping and a derived view of posted and pending debits and credits. Group membership never posts money. |
| Transfer, transfer group, reservation | A movement, related movements with explicit atomicity semantics, and a pending commitment. Correlation alone gives no atomicity guarantee. |
| Relationship, reference, metadata | Scoped associations, external identifiers and bounded context. A customer defines their business meaning. Addresses and names are opaque to the engine. |
| Policy, event | An enforceable constraint and a recorded change. Customer rules can only strengthen platform controls. |

These are design terms. Existing storage and APIs implement a subset.

## Proposed package contract

See [escrow](../domains/escrow/example.yaml) and [marketplace](../domains/marketplace/example.yaml). These are illustrations, outside config.yml. The document format version is independent of HTTP routes and the package release. A package may have no relationships, multiple roots, multiple parents or a graph. Declare cardinality per edge. Only an explicitly hierarchical relation needs a cycle check. Validate both ends within the authorised tenant. Reject unknown fields, duplicate definitions, unresolved references and unbounded or executable input.

A reviewed install binds tenant, ledger, package identity, immutable version and content digest. Bind each proposed instruction to its resolved accounts, asset, policy, template revision and package digest. A new definition requires fresh review. Preserve original definitions for recovery. Never alter existing revision-one seals. Persist a domain-independent journal of IDs, assets, precision, amounts, ordered postings, timestamps, reservations, outcomes and evidence. Uninstall must preserve that journal, its audit trail and the customer's exportable mapping history. If presentation data is absent, display the financial IDs and units directly.

Each package needs its own source, Allium contract, Bend controls, comparison cases, failure schedules, migration fixtures, UI definitions and evidence manifest. Compare a flat chart, two different hierarchies and a many-to-many graph against the same engine. Test invalid policy overrides, foreign references, stale approvals, removal during recovery and readback after removal. A successful escrow comparison cannot qualify another package.

## Migration contract

1. A source adapter maps financial semantics. Retain the source snapshot digest, account and asset mapping, precision, original identifiers, ordering, linked movements and pending outcomes. Use exact integer conversion. Quarantine unsupported semantics and inexact conversions. A balance snapshot alone cannot reconstruct posting history.
2. The customer maps business meaning separately. Bind opaque source references to typed entities, relationships, account groups and terminology. Keep this mapping optional and independently versioned. Never infer tenant membership from names or address segments.
3. An independent observer compares source and destination financial counts, per-account debit and credit totals, outstanding reservations, duplicate handling and missing records. Separately compare mapped entities, edges, cardinalities and unmapped references. Bind both reports to the same source snapshot and mapping digests. Report each result independently, including unknown or blocked. Neither successful import nor a matching net balance alone qualifies migration.
