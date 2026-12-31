# Private synthetic installation

Use a fresh Linux x86-64 runner with Docker Compose, Go 1.27.4, Rust 1.85.1
with wasm32-unknown-unknown, OpenSSL, curl, unzip and a full Git checkout.
From the repository root run `bash local/verify-consumer.sh aws` or replace
aws with cloudflare or gcp. The comparison builds the previous API from
the fixed Git revision in the script. It writes a journal with that host,
upgrades it and checks that it still reconciles. It also starts that host on a
newer journal and requires it to stop without posting. It needs no sibling
checkout.
The [browser preview](preview.md) remains a separate target.

For a client integration, create an empty mode 0700 directory with
`mktemp -d /tmp/consumer.XXXXXXXX`. Run `bash local/run.sh aws --consumer "$dir" 2`
as its owner. The final argument is the number of synthetic scopes.
Wait for ready or process exit. Use the public SDK's ConnectLocal with
https://localhost, the private/api.sock socket, the private/cert.pem
trust anchor and a callback reading the corresponding token from
private/tokens.json on each call. Scope numbers start at one with tenant
synthetic-1. Never retain this directory in evidence. Create the stop
file in the launch directory and wait for a successful exit and the
Cleaned line before removing it. No TCP port is published on the host.

The private launch owner is trusted, including the policy file and local
Dex bridge. Dex verifies synthetic identities through code exchange with
PKCE. Only the scoped session travels to the API. Current policy is read
under the single writer lock. A one-hour per-ledger limit applies to new
debits. When dual control is enabled an independent, current human proof
from the trusted verifier is required. The default synthetic fixture has
dual control off. Its negative controls inject verified facts in a test
harness. This launcher provides no production passkey ceremony.

One provider and replica pair belongs to one writer. Ledger numbers are
exclusive within that pair. Keep a separate ledger per tenant. At most
1024 immutable instructions per tenant fit, including registration.
The first page fixes the statement length. Reconcile after reading all
pages. A failed or missing observation cannot confirm settlement.
A restart preserves provider and replica state within this launch.
Teardown discards the entire installation. This does not test disaster
recovery, deletion of the underlying emulator or production upgrades.
The consumer checks RabbitMQ availability. CDC delivery is assessed
separately in the synthetic ledger comparison.
