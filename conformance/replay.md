# Broker replay and quarantine acceptance for issue 1

Use the approved [delivery model](../specs/delivery.allium), its [initial state](../specs/delivery.initial.json) and [trace](traces.json). This is a concrete comparison of Receive, Replay and Acknowledge. No change to the model or checker.

A consumer that only checks a database collision cannot show that a changed message was removed from RabbitMQ safely. In each disposable profile, use the original bridge bytes and the original broker route. Bind the first valid delivery to the single fixture transfer in TigerBeetle, including the full timestamp, before writing any projection. A stale seed or unknown identity cannot initialise a new projection.

| Message after the first acknowledgement | Required observation |
|---|---|
| Same timestamp, kind and transfer ID with changed amount | Replay with identical=no refuses and keeps the acknowledged state. The store must report a conflict. |
| Repeat that conflict | Reuse the quarantine record without replacing it. |
| Original seed for transfer 101 | Keep the existing seed receipt, with no second projection. |
| Malformed bytes or wrong ledger | Refuse Receive with authentic=no in a fresh delivery session. |
| Exact bytes for transfer 102 | Replay with identical=yes passes. Confirm a duplicate and the complete original write set before Acknowledge. |

For each refusal persist the reason and exact bytes under a content digest in the single synthetic scope. Read back the receipt and its audit row before rejecting without requeue. Check the actual dead-letter copy before disposing of it. A store error, missing row, mismatched audit, early acknowledgement, missing route or changed dead-letter body fails the run. Never accept a rejected transition as a successful business acknowledgement. Compare the projection, inbox and audit after every challenge and reconcile the final posting and balances against TigerBeetle. Require cleanup on all three profiles.

Negative controls must catch malformed or ambiguous identity, missing storage evidence and changed bytes. A loopback-only broker and exact byte equality are deliberate fixture constraints. This comparison does not establish general snapshot ordering, multi-tenant authentication, a lossless dead-letter exchange or production readiness.
