# External synthetic consumer contract

This target interface governs an independently installable headless service.
The existing [headless comparison](../cmd/ledger/README.md) uses a private
Unix socket with a batch journal for each tenant. The [browser preview](../local/preview.md)
uses cookies and a separate ledger. Neither is a network deployment of this
contract. Never expose either fixture as an external API.

## Startup and ownership

A launcher accepts exactly one target. With no external URL it verifies the
approved distribution digest, allocates an exclusive game namespace, starts
a private stack, and retains its opaque installation handle. Local profiles
are aws (Floci DynamoDB), cloudflare (Miniflare Durable Objects), gcp
(Floci Firestore) and postgres (a pinned PostgreSQL container). Each isolates TigerBeetle, RabbitMQ, identity and durable
control-plane state. A failed startup is still subject to owned cleanup.

With an external URL, use an operator-approved HTTPS origin with no userinfo,
path, query or fragment. The issuer, audience, origin and allowed tenant are
independent configuration. Never follow redirects, forward credentials to
another origin, start a fallback stack or run teardown against this endpoint.
Do not derive ownership from a response, URL, account, PID or profile name.
Only a verified handle from this launch can request cleanup. Verify resource
absence on completion, cancellation and error. Unknown cleanup is a failed run.

## Readiness

After TLS and scoped OIDC authentication, GET /ready returns the document in
[the readiness fixture](consumer/ready.json) with Cache-Control no-store.
The contract identifier versions the document only. Paths stay versionless.
The server derives the active tenant from the authenticated grant and checks
Cedar policies again on every operation. Check exact profile, tenant, contract,
scale and all required capabilities against independent expectations. Reject
partial readiness, missing fields, a disabled dependency, incompatible grants
or a non-synthetic target. Availability is a point-in-time observation.
Do not infer permission to bypass dual control, step-up or rolling limits.

## Money and reconciliation

POST /ledgers and /accounts create immutable definitions and zero totals.
Use POST /transfers for transfer, reserve, post, partial and void. The request
fields and scale-seven digit strings follow the headless comparison. Every
issuance debits funding and credits the receiving account. A caller cannot
supply an opening balance or a tenant override. A repeated requestId in the
same tenant returns the original terms only for identical intent. Changed
terms conflict. Account history is read through GET /accounts and stable
statement pages. The server must document any additional capability before
a client uses it. No implied FX or linked-transfer support.

After a disconnect, timeout, invalid response or 5xx, preserve an unknown
outcome. Reconcile first. Retry only the identical authorised request and
requestId. Never fabricate a decline or post a compensating transfer. A 403
denies access. A 409 distinguishes conflicting terms, a reconciliation
mismatch and a refusal. A refusal is final and posted nothing, for example
because an account would be in minus. None permits automatic replacement. GET /reconciliation?ledger=N
must bind a stable journal prefix, pending and posted observations and matching
definitions. Incomplete observation returns 503 and cannot establish success.
Retain receipts and independently check CDC delivery and provider records.

### Public Go client

Import `github.com/abakuc/latinum/sdk/go/latinum`. Connect checks the approved
HTTPS origin and readiness before returning. Supply a token callback bound
to that tenant. ConnectLocal additionally requires the private Unix socket
and installation CA for https://localhost. Close releases idle connections
only. The client never follows redirects or automatically retries a write.

For the linked capability, kind linked carries two same-ledger payments.
The second leg uses secondDebit, secondCredit and secondAmount. Both share
one immutable requestId. For statements, start GET /statements with ledger,
offset=0 and end=0. Carry the returned next offset and fixed end through
subsequent pages of at most 64 instructions. Stop when next equals end.
A statement page is a journal view. Check the reconciliation result too.
A refused instruction has no effect and is not in a statement. GET /refusals
lists it with the engine's codes and pages in the same way. Call Requires with
never-minus before relying on the ledger to refuse an overspend. A host with
settled-at accepts settledAt on whatever moves money. One with
statement-positions also pages by position and shows both times.
