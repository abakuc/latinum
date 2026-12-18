# Disposable fault schedule

Use a fresh scope per profile. Seed two synthetic GBP accounts with 10000 and 0 available minor units. Record the starting ledger timestamp. Submit a transfer of 2500. Retain the operation ID, immutable payload, schedule seed, binary and image digests, versions and input hashes.

1. Kill the sender after the uncertain write and before send. Recover. Repeat in a fresh scope dropping the reply after ledger commit. Race two identical retries and a changed amount. Require one transfer, balances 7500 and 2500, one terminal outcome and a conflict for the altered request.
2. Pause the broker across commit. Restore it and restart the bridge. Kill the consumer before local commit and then after commit before acknowledgement. Inject a duplicate, replay an older snapshot and supply a changed payload with the original key. Require one projection effect, no balance regression, a durable conflict and successful independent reconciliation.
3. Inject a missing queue binding, wrong tenant, malformed payload, stale credentials and external endpoint separately. Require readiness refusal or durable quarantine as appropriate. Observe zero outbound live connections. Never probe an actual live endpoint.
4. Negative controls must catch a retry with a fresh ID even if totals balance, an early acknowledgement with no inbox receipt, a duplicate effect, and an attempted egress. Keep the oracle outside the candidate.
5. Preserve the event journal, redacted observations, assertion outcomes and first failing schedule. Reproduce failures before repairs. Destroy all disposable resources, verify inventory and retain a cleanup receipt even on failure. Missing evidence or cleanup blocks qualification.
