# Approval desk comparison

[Compare Katra identity with the transfer policy](katra/README.md) in a separate synthetic module.

The [connected sandbox](../local/connected.md) uses this browser gateway with the separate Go ledger sender. The standalone comparison below only records dispatch intents.

The Go [approval package](../approval) orchestrates decisions with the shared Cedar policy and Rust Wasm. Install Go 1.27.4 and Rust 1.85.1 with wasm32-unknown-unknown. This directory contains a disposable browser and identity fixture. Only differential tests import legacy.mjs. Never expose the comparison runner as an API.

Run a local, synthetic two-tenant application with a private SQLite database. Use Node 22.23.3 and a WebAuthn-capable browser. No cloud account, Docker or external message delivery is needed for the local passkey directory.

    cd comparison
    bash build.sh
    npm ci --ignore-scripts
    npm run build
    node --test *.test.mjs
    node server.mjs "$HOME/.latinum-lab"

Open http://localhost:8791 on this computer. The listener binds only to IPv4 loopback. Use the same directory on restart. A new private directory receives a database and invitations.json with per-person, one-use enrolment secrets valid for one day. Keep that file private. Do not share the whole file with a participant. Deliver only their own invitation over a trusted channel. This example has no password reset or recovery back door. Use a fresh directory for a fresh exercise.

## Try it

1. With the default config.yml, choose Ferenginar Treasury or Tower of Commerce and enrol each person with First visit. Use separate browser profiles for each participant. A registered passkey signs in and verifies sensitive requests. Use a fresh passkey for every person. Use the GBP ledger for this exercise. EUR and USD have independent directories.
2. Zek saves a connection draft. For the passkey directory, Quark, Rom and Nog each sign in within five minutes of the test. For Work, all three complete Test Work sign-in for draft before testing. Refresh the page to see a new draft. Zek tests the connection. Ishka checks the exact draft and activates it with a different passkey. Activation clears old authority. Everyone signs in again.
3. Quark proposes payment one to supplier for £60.00. Repeat with payment two. Rom and Nog each receive durable inbox entries. Refresh to check for new messages. Approve one payment as both reviewers. The other cannot release because it would exceed the rolling limit. No email or external notifications are sent.
4. Below 5000 pence of cumulative exposure one independent approval is sufficient. At or above it require two. Enforce the 10000 pence maximum over the prior 24 hours at submission and again when voting. Queued items expire after 15 minutes. Cancel and repropose under a fresh ID if the required tier increases. The latest committed version contains notices, charges and dispatch intents. The console never posts to a live ledger.
5. Administrator disable is an immediate safety stop. It cannot enable payments. Draft and separately activate a new generation to resume, even for a rollback. Outstanding items from the old generation are superseded. The two bootstrap administrators cannot propose or review.

## Work connector

The optional operator file work.json in the private directory installs the local Work broker. It is operator-managed, never accepted over HTTP. The console allows the tenant to enter exact group identifiers, preview the maximum ledger grants and test them against signed logins. Use a separate registration for each scope. Work requires the fixed local Dex issuer http://127.0.0.1:5556, connector work and redirect http://localhost:8791/callback, S256 PKCE, RS256, federated:id and groups. Keys and token endpoints are pinned relative to that issuer. No arbitrary URL discovery. Never use customer credentials with this configuration.

Each top-level key is a full configured ledger scope such as north/gbp7. Its object contains issuer, connector, clientId, clientSecret and people. For each configured payment operator and reviewer (default IDs alice, bob and carol) supply sub and upstream, the exact signed broker subject and federated user ID. No email matching. Protect the directory and the file. Restart to rotate a trust anchor. The previous mapping cannot authorise a Work session after a change. Re-test and independently activate a new draft. A Work login supplements a passkey and cannot enrol one.

## Verification boundary

The browser workflow exercises registration and repeated authentication using Chromium virtual authenticators, and tests the Work path against a separate synthetic signed OIDC issuer with the broker claim format. The disposable ledger tests use actual Dex separately. The domain comparisons run against the three emulated stores using synthetic ceremony inputs. The console uses SQLite for a bounded exercise. Historical versions contain the complete scope, so storage grows with each change. Never use this local server as a public service. This exercise does not provision enterprise directories, deliver external messages, certify human uniqueness or operate a live dispatcher.
