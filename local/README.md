# Disposable transfer exercise

This is a Linux x86-64 integration fixture. Run on an isolated disposable CI runner with Docker Compose v2, Go 1.27.4, Rust 1.85.1 with wasm32-unknown-unknown, curl and unzip. From the repository root choose one command.

```sh
bash local/run.sh aws
bash local/run.sh cloudflare
bash local/run.sh gcp
```

Run one profile at a time per checkout. The preparation step downloads the pinned TigerBeetle archive, Go modules, container images and locked npm dependencies. No cloud account is required. The application services share a loopback-only network namespace and expose no host ports. The broker uses a disposable identity. The Linux test uses a relaxed seccomp profile for the ledger and bridge to access io_uring. Use a dedicated disposable host. Never mount production data or credentials.

The harness seeds a ledger and waits for the seed event. It kills a sender after the uncertain write and restarts it against the same store. It kills that sender after the ledger commits, before the control store receives a terminal result. Two retries race a changed amount. The consumer is killed before its transaction and again after commit before acknowledgement. The supervisor compares the payload digests, verifies the stored projection, inbox, audit and outbox records, and checks broker redelivery. The harness checks final balances and destroys the named Compose project and volumes. Cleanup is destructive within that disposable project.

The fixed single-tenant application records immutable write sets under a local store. AWS uses Floci DynamoDB, Cloudflare uses Miniflare with a SQLite-backed Durable Object, and GCP uses Floci Firestore. The store is an internal fixture with no identity service. Its receipt handling is limited to one operation, one asset and one projection. It does not provide an API for customer traffic.

This exercise is narrower than [the fault schedule](../conformance/rig.md). The four process failures share one synthetic operation. They do not cover independent fault schedules, broker outage, storage failover, stale projections or malicious input. Independent evaluation, real cloud qualification, live banking and release are outside this fixture.

## Broker challenges after recovery

The [replay schedule](../conformance/replay.md) uses the same RabbitMQ exchange after the successful acknowledgement. The consumer checks the original projection, inbox and audit before handling each replay. The changed amount is delivered twice. Both deliveries are rejected, and the second reuses the first quarantine record. The old seed, malformed bytes and wrong ledger are also quarantined. Only an exact replay returns through the successful acknowledgement path. Expect six `broker replay=` lines per provider and one final balance check.

The single scope uses a SHA-256 key over the original bytes for quarantine. Each receipt and its audit copy store the reason and Base64 payload. The fixture limits parsed events to 8 KiB. Storage failures leave the message outstanding. After rejection the harness checks the dead-letter copy and its RabbitMQ death header. A missing copy fails the exercise even though the store retains the evidence. All data is synthetic and is destroyed with the disposable scope. The stale case covers the known seed and one posting. It does not implement a general snapshot rebuild or guarantee broker availability.

## Startup refusal checks

Run `bash local/refusal-test.sh` to exercise unsupported configuration using local sentinels. It needs no Docker daemon. The disposable runner accepts a local Unix socket, explicitly defaults to /var/run/docker.sock and refuses nondefault Docker contexts, external builder selectors and the endpoint variables listed in run.sh. The fixture does not take arbitrary service URLs. Never supply credentials or real endpoints.

The Go client checks HTTP method, origin and path, refuses redirects and checks the actual socket target before dialing. A fresh broker must log the denial of an invalid synthetic credential and return the mandatory probe before the projection binding is installed. After binding, the launcher checks the probe on the projection queue and its dead-letter copy. These probes are drained before the bridge starts. Launch still needs the real bridge event and a verified seed receipt. See the [readiness challenges](../conformance/readiness.md).
