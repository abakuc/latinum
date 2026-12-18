# Latinum

A specification-first project for a self-hosted double-entry ledger using TigerBeetle and RabbitMQ.

**[Open the Abakuc ledger lab](showcase/README.md)** to explore 34 lessons, a reusable Unimatrix proof and an offline OCAF recovery assessment.

The [first milestone](https://github.com/abakuc/latinum/issues/1) is a synthetic transfer that survives a lost reply and duplicate event delivery across three local cloud profiles. There is no deployable release yet.

Review the [behavioural contract](specs/contract.md), [proof scope](proofs/README.md) and [fault schedule](conformance/rig.md). Each trace starts at its model's initial valuation. A step lists the event, arguments in surface order, expected acceptance and resulting stage.

The [ledger exercise companion](specs/tigerlings/README.md) maps the Tigerlings topics to finite specifications, arithmetic lemmas and implementation challenges.

The [reference index](specs/reference/index.md) and [proof scope](specs/reference/README.md) cover ledger flags, request results, FX, returns and the other coding recipes.

See the proposed [identity and transfer approval contract](specs/authority/README.md) for provider onboarding, Cedar permissions and optional maker-checker routes.

Run the [synthetic Cedar comparisons](conformance/authority/README.md) to exercise provider aliases, thresholds, approval, rejection and revocation without connecting an identity provider.

The lab also includes an offline [provider mapping preview](local/README.md#preview-the-mapping). The disposable stack exercises two Dex instances, Cedar and a durable release before posting.

[Start the approval desk](enterprise/README.md) for tenant-managed provider activation, passkey review, persistent notifications and rolling GBP limits.
