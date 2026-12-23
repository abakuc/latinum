# Disposable transfer exercise

This is a Linux x86-64 integration fixture. Run on an isolated disposable CI runner with Docker Compose v2, Go 1.27.4, Rust 1.85.1 with wasm32-unknown-unknown, curl and unzip. From the repository root choose one command.

```sh
bash local/run.sh aws
bash local/run.sh cloudflare
bash local/run.sh gcp
bash local/run.sh postgres
```

Run one profile at a time per checkout. The preparation step downloads the pinned TigerBeetle archive, Go modules, container images and locked npm dependencies. No cloud account is required. The application services share a loopback-only network namespace and expose no host ports. The broker uses a disposable identity. The Linux test uses a relaxed seccomp profile for the ledger and bridge to access io_uring. Use a dedicated disposable host. Never mount production data or credentials.

The harness seeds a ledger and waits for the seed event. It kills a sender after the uncertain write and restarts it against the same store. It kills that sender after the ledger commits, before the control store receives a terminal result. Two retries race a changed amount. The consumer is killed before its transaction and again after commit before acknowledgement. The supervisor compares the payload digests, verifies the stored projection, inbox, audit and outbox records, and checks broker redelivery. The harness checks final balances and destroys the named Compose project and volumes. Cleanup is destructive within that disposable project.

The fixed single-tenant application records immutable write sets under a local store. AWS uses Floci DynamoDB, Cloudflare uses Miniflare with a SQLite-backed Durable Object, GCP uses Floci Firestore, and the postgres profile uses a pinned PostgreSQL container with insert-only records under READ COMMITTED ([#98](https://github.com/abakuc/latinum/issues/98)). The internal fixture uses the isolated sign-in exercise below. Its receipt handling is limited to one operation, one asset and one projection. It does not provide an API for customer traffic.

This exercise is narrower than [the fault schedule](../conformance/rig.md). The four process failures share one synthetic operation. They do not cover independent fault schedules, broker outage, storage failover, stale projections or malicious input. Independent evaluation, real cloud qualification, live banking and release are outside this fixture.

## Broker challenges after recovery

The [replay schedule](../conformance/replay.md) uses the same RabbitMQ exchange after the successful acknowledgement. The consumer checks the original projection, inbox and audit before handling each replay. The changed amount is delivered twice. Both deliveries are rejected, and the second reuses the first quarantine record. The old seed, malformed bytes and wrong ledger are also quarantined. Only an exact replay returns through the successful acknowledgement path. Expect six `broker replay=` lines per provider and one final balance check.

The single scope uses a SHA-256 key over the original bytes for quarantine. Each receipt and its audit copy store the reason and Base64 payload. The fixture limits parsed events to 8 KiB. Storage failures leave the message outstanding. After rejection the harness checks the dead-letter copy and its RabbitMQ death header. A missing copy fails the exercise even though the store retains the evidence. All data is synthetic and is destroyed with the disposable scope. The stale case covers the known seed and one posting. It does not implement a general snapshot rebuild or guarantee broker availability.

The two paragraphs above describe the disposable demo in `cmd/demo`. The connected sandbox consumer in `internal/cdc` follows the same rule for its own queue, `latinum.connected.projection`:

- **Startup.** It declares a dead-letter route to `latinum.connected.projection.dlq` and sends a probe through it while both queues are empty. A queue declared without the route stops startup, so recreate the lab broker after upgrading.
- **Permanent refusals.** These are malformed or ambiguous bytes, an unmapped ledger, an invalid transfer ID, a transfer that does not match the ledger, and changed bytes for an existing receipt. Each is stored as `quarantine-<reason>-<sha256>` with an audit copy, then rejected. The consumer confirms that the dead-letter copy arrived and carries on with the next event.
- **Temporary failures.** A failed ledger lookup or a store outage backs off and retries. After five attempts the event is dead-lettered with the reason `unavailable`. The quarantine record is written only if the store accepts it; the dead-letter copy keeps the bytes in every case.
- **Fatal conditions.** Only a broker or channel failure, or a dead-letter copy that does not arrive, stops the sandbox.

`TestConnectedDeadLetters` exercises each case against the real broker, store and a fresh replica in every provider comparison.

## Startup refusal checks

Run `bash local/refusal-test.sh` to exercise unsupported configuration using local sentinels. It needs no Docker daemon. The disposable runner accepts a local Unix socket, explicitly defaults to /var/run/docker.sock and refuses nondefault Docker contexts, external builder selectors and the endpoint variables listed in run.sh. The fixture does not take arbitrary service URLs. Never supply credentials or real endpoints.

The Go client checks HTTP method, origin and path, refuses redirects and checks the actual socket target before dialing. A fresh broker must log the denial of an invalid synthetic credential and return the mandatory probe before the projection binding is installed. After binding, the launcher checks the probe on the projection queue and its dead-letter copy. These probes are drained before the bridge starts. Launch still needs the real bridge event and a verified seed receipt. See the [readiness challenges](../conformance/readiness.md).

## Sign-in and transfer authority

Two pinned Dex instances share only the disposable network. One supplies synthetic password identities. The other authenticates against it as an OIDC client. The scripted browser follows a fixed code flow with S256 PKCE, a fresh session per actor and a one-use callback. It never listens on a host port. All credentials in these YAML files are deliberately public fixture strings. Never reuse them. Loopback HTTP is for this isolated comparison only.

The issuer, connector and exact subject pair select one person in directory.json. Group data comes from this synthetic directory, not an email or upstream group synchronisation. Cedar checks the intersection with the ledger grants. A second login for the checker is bound to the proposed instruction. Password reauthentication here does not establish phishing-resistant authentication.

The store races two outcomes in a separate scope, then races two copies of the real approval. It checks the proposal and audit, a single conditional decision, its audit, charge and dispatch, and refusal of a later stop. The sender recomputes the fixed instruction seal from its own configuration pin before reservation, submission and retry. The charge is one immutable marker for this single-payment scope. It does not implement a shared rolling limit. The processes trust each other inside the isolated namespace.

## Preview the mapping

Open Connection.html in the Latinum-lab artifact or use Node 22 from the repository root.

    npm ci --prefix local --ignore-scripts
    npm ci --prefix conformance/authority --ignore-scripts
    node --test local/broker.test.mjs
    node local/console.mjs /tmp/Connection.html

The page previews all nine combinations using the fixture role resolver. It exports only a proposed generation. It has no activation API. A new mapping or issuer requires independent approval, new registration, a reviewed sender pin and fresh isolated tests.

## Evidence

The synthetic ledger workflow retains a per-provider authority snapshot, receipt and separate OCAF RC-001 replays after cleanup. The revision identifies the checked-out CI tree, including a possible pull request merge commit. The consistency check rejects a changed actor. The inputs are supplied by trusted test processes and do not establish independence.

The GBP 25 posting is outside RC-001's example scale. The separate examples assign the two roles to Alice and Bob and bind the context to the snapshot digest. At GBP 5000 a separate reviewer is permitted and self-review is blocked. GBP 55000 with only one reviewer is blocked. All three require reassessment at expiry. These scenarios do not assert that OCAF evaluated the original payment or authorise a real one.
