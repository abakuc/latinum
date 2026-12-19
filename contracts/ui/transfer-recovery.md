# Transfer recovery across clients

Interaction contract for web, desktop and terminal. The API is the only authority. A client never opens a TigerBeetle connection, accepts a role from a form, evaluates Cedar to grant permission, or treats a local action as a settled transfer.

## Operator journey

After sign-in, bind the view to the subject, tenant, ledger, account and currency. Show the snapshot time next to the available balance. Preserve the selected transfer and its reference while a reviewer navigates the queue. Display the instruction, amount, parties, state and action history together. Provide a keyboard path for every action. Announce status changes in text. Avoid confirmation dialogs that obscure the instruction.

The connected design requires OIDC through the identity host, scoped account queries and history, a stable reservation ID, independent approval of the exact sealed instruction with step-up, settlement lookup, then a separate reconciliation result with its evidence reference. All permissions, votes, rolling limits, posting and reconciliation checks run on the server.

## Acceptance scenarios

| Stimulus | Required observation |
| --- | --- |
| Double submission | One stable instruction ID. A changed request cannot reuse it. |
| Connection lost after sending | Display Unknown. Allow status lookup under the original ID. No implicit repost. |
| Older response arrives late | Keep the newest authoritative version for the same scope and identity. |
| Session expires during review | Discard the action. Require renewed identity and fresh state before another attempt. |
| Two reviewers act concurrently | Show only the committed votes and outcome after a fresh read. |
| Tenant changes | Clear the previous view, selections and pending responses before displaying the new scope. |
| Restart after send | Recover the original reference from protected storage and query the matching scope. |
| Maximum amount | Preserve exact integer minor units through input, transport and display. Never use floating point for balances. |
| Resource exhaustion | Mark the view incomplete, block unsafe actions and provide a path to the full record. |
| Interrupted reconciliation | Never report success without an authoritative completed comparison for that snapshot. |

## First executable example

Select TX-1842, a £60.00 outgoing reservation from GB-0042. The reply was lost. The offline example returns Reserved on lookup. The operator must still see that settlement has not occurred and reconciliation is unchecked. Calling lookup twice must produce the same state. An expectation of Settled must fail.

This example covers a single response path. Each client needs its own implementation evidence for every scenario, including keyboard, assistive technology and constrained resources. A simulation does not demonstrate server idempotency, identity verification, a real posting or recovery after a distributed failure.

The [connected sandbox](../../local/connected.md) adds an authenticated read-only snapshot shared by all three surfaces. The browser hosts all mutations. Reservation and settlement occur after the approved release. A paired viewer cannot approve or retry an instruction.
