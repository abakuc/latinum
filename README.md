# Latinum

A self-hosted double-entry ledger project using TigerBeetle and RabbitMQ. The connected sandbox demonstrates escrow. See the [financial core and domain audit](contracts/domain-boundary.md) and [proposed architecture](docs/adr/0001-domain-boundary.md) for the separation in progress.

[Compare synthetic charging and fleet credits](specs/energy.md) with the two-book recovery test.

[Try the disposable developer preview](local/preview.md) with `make preview PROVIDER=aws`, or select cloudflare, gcp or postgres.


**[Run the connected sandbox](local/connected.md)** with separate GBP, EUR and USD ledgers, seven-place amounts, passkey review, TigerBeetle reservation and settlement, reconciliation and read-only terminal and native viewers.

    ./latinum

Use `./latinum --desktop` for the [Linux desktop](apps/desktop/README.md). Both clients share the [ledger workspace](local/workspace.md), including transfer drawers, paginated statements and date filters.

[Try a split, refund and reversal](local/programme.md) or start a disposable RabbitMQ lab with `./latinum --profile aws`, `cloudflare`, `gcp` or `postgres`.
[Authenticated consumer](local/consumer.md) runs through the public Go client against an isolated provider.

[Headless financial comparison](cmd/ledger/README.md) runs independently of business packages, the sandbox and client assets.

[Register a ledger and account](local/registration.md) through the versionless API in a disposable connected provider.

A sandbox from an earlier release [needs a new directory](local/connected.md#currency-ledgers-and-upgrades). Open [localhost:8791](http://localhost:8791) once the ledger is ready. [Configure the team](config.yml) before the first launch or use the [default roles and payment walkthrough](local/connected.md#who-does-what).


**[Open the Abakuc ledger lab](showcase/README.md)** to explore 34 lessons, a reusable Unimatrix proof and an offline OCAF recovery assessment.

[Preview the optional native workstation](apps/workstation/README.md) to explore a lost reservation reply with offline synthetic data.

The [first milestone](https://github.com/abakuc/latinum/issues/1) is a synthetic transfer that survives a lost reply and duplicate event delivery across three local cloud profiles. There is no deployable release yet.

Review the [behavioural contract](specs/contract.md), [proof scope](proofs/README.md) and [fault schedule](conformance/rig.md). Each trace starts at its model's initial valuation. A step lists the event, arguments in surface order, expected acceptance and resulting stage.

The [ledger exercise companion](specs/tigerlings/README.md) maps the Tigerlings topics to finite specifications, arithmetic lemmas and implementation challenges.

The [reference index](specs/reference/index.md) and [proof scope](specs/reference/README.md) cover ledger flags, request results, FX, returns and the other coding recipes.

See the proposed [identity and transfer approval contract](specs/authority/README.md) for provider onboarding, Cedar permissions and optional independent reviews.

Run the [synthetic Cedar comparisons](conformance/authority/README.md) to exercise provider aliases, thresholds, approval, rejection and revocation without connecting an identity provider.

The lab also includes an offline [provider mapping preview](local/README.md#preview-the-mapping). The disposable stack exercises two Dex instances, Cedar and a durable release before posting.

[Run the approval comparison](comparison/README.md) for tenant-managed provider activation, passkey review, persistent notifications and per-ledger rolling limits.

See the [versionless transfer API](local/connected.md#transfer-api) for scoped lookup and settlement evidence.

See the [release gates](contracts/release.md) and [M3 recovery profile](contracts/m3.md) for the frozen candidate and evidence requirements.
Reproduce the [frozen M3 review inputs](conformance/m3-review/README.md) offline.

## Runtime boundaries

The [Go approval package](approval) owns the bounded queue, provider activation and conditional updates. Its service accepts the identity host’s native passkey methods. The host supplies current membership and a transactional store. The shared Cedar policy checks payment operator and reviewer permissions. [Rust](core/src/approval.rs) computes rolling exposure, quorum and release through Wasm. No web, desktop or terminal dependency is required.

[cmd/demo](cmd/demo) is a disposable integration runner for a fixed synthetic transfer, process recovery and RabbitMQ CDC. It is not an API server. The browser, SQLite and OIDC fixtures under comparison exercise the Go and Wasm implementation with synthetic identities. They are excluded from the headless package.

## Licence

Latinum is released under the [MIT License](LICENSE).
