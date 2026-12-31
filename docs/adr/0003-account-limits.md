# ADR 0003: Let the engine enforce account limits

## Status

Proposed, 2026-12-31. Owner review pending.

## Context

The public API accepts an overspend, and a refusal by the engine stops the tenant. Applications can only check a balance before paying, which races.

## Decision

Add an optional limit at account registration, enforced by TigerBeetle, and record a definite refusal as the final result of its journal slot. Checking the balance in the host was rejected because it duplicates the engine and depends on a single writer. A numeric overdraft floor was rejected because an overdraft is a loan and should be recorded as one.

## Consequences

Existing accounts are unchanged. A limit cannot be added or removed later. A refused request ID stays consumed. A host cannot be rolled back past a recorded refusal.

## Evidence

[Account limits](../../specs/limits/README.md) gives the rules. The [stress market](https://github.com/abakuc/latinum/issues/116#issuecomment-8257832685) recorded the current behaviour.

## Supersedes

None.
