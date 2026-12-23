# Disposable developer preview

Run on a dedicated Linux x86-64 development machine with Docker Compose v2,
io_uring, make, Bash, util-linux, Git 2.46+, GNU tar, gzip, unzip, curl, a C
compiler, Go 1.27.4, Node 22.23.3 and Rust 1.85.1 with wasm32-unknown-unknown.
Allow capacity for two disposable provider scopes. The build needs network
access to download pinned tools and dependencies. No cloud account is needed.
Never use production data or credentials. The [fixture](README.md) relaxes
seccomp for development replicas.

From a clean checkout run the full cycle with one command.

    make preview PROVIDER=aws

Choose aws (Floci), cloudflare (Miniflare), gcp (Floci GCP) or postgres (PostgreSQL). For interactive
use, run these commands in order instead, one provider per checkout.

    make up PROVIDER=aws
    make demo
    make verify
    make chaos
    make evidence
    make down

* **up** waits for the browser gateway and ledger worker. Open
  http://localhost:8791 and use the printed invitation file locally. Follow
  the [payment walkthrough](connected.md). The browser sandbox stays available
  until shutdown.
* **demo** runs the [headless comparison](../cmd/ledger/README.md) against
  a separate private replica and provider store. It exercises registration,
  reservation, settlement, partial capture, void and restart. It cannot
  alter the browser ledger.
* **verify** exercises endpoint refusal, Go and Wasm comparisons and the
  local consumer. Every step checks that the browser lab remains available.
* **chaos** runs the existing [recovery exercise](README.md) with fresh
  TigerBeetle, RabbitMQ, Dex and provider state, then verifies cleanup.
* **evidence** requires three successful steps and unchanged log digests.
  Keep the printed private run directory. Verify the compact summaries with
  `sha256sum -c SHA256SUMS` in its evidence subdirectory. The digest in
  each stage file covers the full log retained one directory above.
* **down** requests shutdown through the original supervisor. It verifies the
  launcher's cleanup marker before clearing the session. Keep private logs
  out of shared artifacts. If stopped abnormally, inspect up.log and the
  exact disposable Compose project before removing the current marker.
  Avoid concurrent runs, source edits or checkout moves during a session.

## Rebuild the source archive

In a trusted Git checkout, `make dist` packages committed HEAD with a revision
file. Run `(cd dist && sha256sum -c SHA256SUMS)`, then extract the named
archive into an empty directory and run the preview from its latinum folder.
Verify a received archive against a separately trusted digest before extraction.
The preview workflow repeats the archive build, checks byte identity and
runs all three profiles outside Git on disposable runners.

This is an unsigned source rehearsal with customer-local comparisons. Its
records cannot establish provenance or independent qualification. State
survives process restarts within the demonstrated comparisons only. There
is no upgrade, rollback, durable installation, bank simulator, live
deployment or release decision. See the [remaining gates](../contracts/release.md).
