# Register a synthetic ledger and account

First uncomment `registrar: true` under the chosen GBP workspace in config.yml. Start a disposable connected provider with `./latinum --profile aws` on Linux x86-64. Substitute `cloudflare`, `gcp` or `postgres` for the other local profiles. The directory and replica last for this lab only. The standard standalone viewer has no provider store.

Use a fresh directory and [activate the team](connected.md#who-does-what). Set `registrar: true` on one scale-seven workspace per tenant in config.yml before launch. The example keeps this permission off until explicitly enabled. Only current admins of that workspace can register new currency ledgers and their custom accounts. Configured workspaces retain their existing charts. A new registration grants no membership, spending permission, automatic funding or access to the transfer console.

From the signed-in registrar workspace, use the same origin, session cookie and JSON headers as the console. Set `X-Latinum-Context` to the scope, person and generation from `GET /queue`, joined with vertical bars. The gateway checks this against the session. It derives the tenant independently. For example, register a ledger using `POST /ledgers`.

```json
{"requestId":"jpy-book","currency":"JPY"}
```

Use the returned ledger number as a decimal string in `POST /accounts`. Replace LEDGER with that value.

```json
{"requestId":"cash","currency":"JPY","ledger":"LEDGER","address":"asset:cash","type":"asset"}
```

Ledger registration creates the funding, escrow and beneficiary accounts without postings. Custom accounts use the existing address rules and normal sides. Up to 61 custom identities can be reserved per ledger, including incomplete requests. The provider reserves the request and identity together. The worker records uncertainty before creating missing accounts and checks immutable fields and timestamps before confirmation. A later transfer can change balance counters.

Keep the exact request for recovery. An identical retry returns the same registration after checking authority and TigerBeetle. A 409 indicates a conflicting claim, full chart or missing confirmed parent. On a timeout or 503 the outcome is unknown. Recheck the session and retry with the same request ID and body. Never treat a missing response as permission to issue a different request.

See the [API contract](../contracts/openapi/sandbox.yaml) and [model limits](../specs/registration/README.md). The synthetic comparisons use a separate funding transfer on an isolated test replica. They confer no production qualification.
