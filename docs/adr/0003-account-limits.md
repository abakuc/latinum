# ADR 0003: Never let an account go into minus

## Status

Accepted, 2026-12-31. [Approved by the owner](https://github.com/abakuc/latinum/pull/121#issuecomment-8258382035).

## Context

The public API accepts an overspend, and a refusal by the engine stops the tenant. Applications can only check a balance before paying, which races.

## Decision

Protect every new account on its normal side with TigerBeetle's own flag, without an option, and record a definite refusal as the final result of its journal slot. Reconciliation evaluates the rule again from the engine's totals.

An optional limit was rejected because the owner requires the rule everywhere and a debit-normal issuer does not need an exception. Checking the balance in the host was rejected because it duplicates the engine and depends on a single writer. A numeric overdraft floor was rejected because an overdraft is a loan and should be recorded as one.

## Consequences

Accounts created earlier can be read and reconciled but not used for new transfers. A refused request ID stays consumed. A host cannot be rolled back past a protected account or a recorded refusal.

## Evidence

[No account in minus](../../specs/limits/README.md) gives the rules. The [stress market](https://github.com/abakuc/latinum/issues/116#issuecomment-8257832685) recorded the current behaviour.

## Supersedes

None.
