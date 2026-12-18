# Synthetic transfer authority comparison

Run with Node 22 from this directory.

    npm ci --ignore-scripts
    npm test

This example exercises the [proposed contract](../../specs/authority/README.md) using the Cedar WebAssembly authorizer. It is an isolated, single-process conformance fixture. It has no listener, credentials, cloud client or TigerBeetle sender. It does not change the existing demo.

* The directory in test.mjs stands in for verified Dex claims, per-connection group mappings, a trusted identity registry and live ledger memberships. It cannot authenticate anyone. The same email deliberately appears on unrelated accounts.
* Only the synthetic server supplies beneficiary history, exemption eligibility, trusted time and policy versions. The fixture admits one GBP transfer per request. Its shared counter represents an exposure window without reset. A changed route requires a new decision. Repeated reservations fail closed. Production retry must look up the existing durable operation.
* In-memory challenge handles represent successful step-up ceremonies. The handles expire after five synthetic ticks. Only a distinct human with a live checker grant can approve or reject. Cancellation is for the original maker.
* The release result is a sealed instruction for inspection. A synchronous method models a conditional write. Production needs durable atomic reservation, denial audit, outbox, recovery and concurrency checks on every provider.
* Tests compare selected behaviours. They do not establish equivalence to the finite models, protect against an untrusted process or qualify real identity providers. No policy in this directory is active on customer traffic.
