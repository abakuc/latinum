# ADR 0002: Account for metered delivery separately from credit

## Status

Proposed, 2026-12-29. Owner review pending.

## Context

A connector can deliver energy even when pricing evidence is missing. Currency-specific defaults in the sandbox would give energy accounts the wrong semantics.

## Decision

Bind one immutable unit to each ledger. Use KWH at scale seven and a separate GBP ledger for the credit. Keep eligibility and pricing in the host. Converting an existing currency ledger would change historical interpretation.

## Consequences

A session can span two independently recoverable effects. The host must enforce asset admission and compare both histories. Arbitrary precision and live settlement remain outside the experiment.

## Evidence

[Headless host](../../cmd/ledger/README.md) documents current precision. [Domain separation](0001-domain-boundary.md) and the [proposed contract](../../specs/energy.md) describe the extension.

## Supersedes

None.
