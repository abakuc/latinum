# Disposable transfer exercise

This is a Linux x86-64 integration fixture. Run on an isolated disposable CI runner with Docker Compose v2, Go 1.27.4, Rust 1.85.1 with wasm32-unknown-unknown, curl and unzip. From the repository root choose one command.

```sh
bash local/run.sh aws
bash local/run.sh cloudflare
bash local/run.sh gcp
```

Run one profile at a time per checkout. The preparation step downloads the pinned TigerBeetle archive, Go modules, container images and locked npm dependencies. No cloud account is required. The application services share a loopback-only network namespace and expose no host ports. The broker uses a disposable identity. The Linux test uses a relaxed seccomp profile for the ledger and bridge to access io_uring. Use a dedicated disposable host. Never mount production data or credentials.

The harness seeds a ledger, observes a seed event to check the bridge, discards a transfer reply, retries the same ID and compares the result with a ledger lookup. It closes the AMQP channel after storing the projection and before acknowledging the delivery. A redelivered event must match the original bytes and the receipt, and a changed payload must conflict. The harness checks final balances and destroys the named Compose project and volumes. Cleanup is destructive within that disposable project.

The fixed single-tenant application records immutable write sets under a local store. AWS uses Floci DynamoDB, Cloudflare uses Miniflare with a SQLite-backed Durable Object, and GCP uses Floci Firestore. The store is an internal fixture with no identity service. Its receipt handling is limited to one operation, one asset and one projection. It does not provide an API for customer traffic.

This exercise is narrower than [the fault schedule](../conformance/rig.md). Dropping a return value and closing a channel do not cover process termination, failover, stale projections or malicious input. Independent evaluation, real cloud qualification, live banking and release are outside this fixture.
