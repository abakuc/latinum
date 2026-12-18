# Local readiness challenges for issue 1

Exercise Prepare and Launch in [isolation](../specs/isolation.allium) against the existing frozen refusal rows. The model requires isolated synthetic inputs before preparation and observed health before launch. No new model events or evaluator changes.

1. Before starting a disposable stack, refuse nonempty endpoint overrides and a remote Docker host or context. Refuse unsupported profiles. A test sentinel must detect any attempted call to Docker or a downloader. Never contact a live address. Keep the fixture network limited to loopback.
2. The Go control-store client must reject an unrecognised origin, path or redirect. At dial time accept only the exact local address for the selected service. Use injected recording transports for negative tests. The ledger client and bridge keep literal loopback arguments.
3. In the isolated broker namespace, verify that a known invalid fixture credential cannot open a session. Require an authentication refusal, not an outage or timeout. Test a missing projection binding by sending a mandatory probe before binding. Require an unroutable return with the original bytes and a refused Launch that preserves prepared state. A publisher confirm alone only shows broker acceptance.
4. Bind the queue and repeat the probe. Verify receipt, reject without requeue and inspect the matching dead letter before acknowledging that copy. A positive path also requires the real bridge seed and a durable seed receipt. No business operation may be reserved until readiness passes.
5. Exercise this sequence on all three disposable profiles. Each run must still pass the broker replay schedule and reconcile its posting before verified cleanup.

The probes are synthetic topology tests outside the CDC consumer. They must be drained before starting the bridge. Never inject invalid credentials into a real service. These checks do not qualify an operator-controlled Docker daemon, an arbitrary compose override, real service credentials or production networking.
