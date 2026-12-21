# ADR 0001: Separate financial records from customer domains

## Status

Proposed, 2026-12-21. Owner review pending. This record grants no runtime or installation authority.

## Context

The [source audit](../../contracts/domain-boundary.md) found a shared book that required an escrow chart. A marketplace cannot safely reuse a resolver that assumes the same source account for every payment. Historical IDs, approvals and recovery depend on the exact meaning and order of the original accounts.

## Decision

Use three layers.

1. The financial core owns ledger identities, typed accounts, postings, reservations, atomicity, precision, conservation, idempotency, immutable evidence and tenant checks. It can run without a business package.
2. The application host verifies the actor, binds a reviewed package revision to a tenant and ledger, validates constraints, obtains approvals and submits financial instructions. Every client uses the same versionless API. Only trusted services have provider and engine credentials.
3. Customer-owned packages describe business entities and relationships, terminology, account templates, additional restrictions, workflow choices and views. They can propose instructions and narrow authority. They cannot issue credentials, extend a tenant boundary, write to the engine or relax a financial check.

Encoding the business hierarchy in account IDs would couple reorganisation to financial history. Making a general script engine the extension boundary would expose financial authority to unreviewed code. Use bounded declarative data and reviewed, pinned resolvers instead.

## Consequences

Keep the original reference package available for historical interpretation and verification. Removing a package disables new use and preserves financial history. Stored facts must remain readable without executing package code. Older commands still require their exact retained resolver for recovery. A missing resolver blocks dispatch and raises an exception.

The first extraction preserves the sandbox. Declarative installation, package-neutral API projections, customer-owned mappings, removal and independent package qualification still require specifications and comparisons.

## Evidence

- [Audit and extraction issue #58](https://github.com/abakuc/latinum/issues/58)
- [Original posting rules](https://github.com/abakuc/latinum/blob/a9dda35ab964ee2c51afe43835134ebfbd3cc72a/internal/book/plan.go)
- [Registration evidence #49](https://github.com/abakuc/latinum/issues/49) and [revision evidence #54](https://github.com/abakuc/latinum/issues/54)

## Supersedes

None.
