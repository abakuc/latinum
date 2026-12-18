# Demonstrate Abakuc with a partial capture

Download **Latinum-lab** from a successful [main build](https://github.com/abakuc/latinum/actions/workflows/showcase.yml?query=branch%3Amain).
Extract it, compare the HTML digest with the one in the trusted run summary and open Latinum.html. No backend, installation or network connection is needed for the interactions. Links to source and hosted evidence require a connection.

1. Try 71 against a hold of 70. The example leaves 70 held. Capture 25 instead and see the unused 45 released. The two choices illustrate separate attempts.
2. Inspect Partial in the pending model and challenge withinHold. Choose another rule to explore the other lessons. This reads the expected starting stage, transition and required inputs from conformance cases. It is a teaching aid. It does not infer production facts or execute the Allium compiler.
3. Visit the [Unimatrix proof example](https://github.com/abakuc/unimatrix/tree/d7afba43a72570028db44e00bff884a5600ec09e/examples/latinum) for the checked derivation using finance-allocation. Compare it with [the real engine tests](../conformance/lessons/README.md).
4. Replay the [OCAF control](https://github.com/abakuc/ocaf/blob/2d81cee2c589a68dad1d71aa5056643628b40e0f/docs/latinum.md). The WebAssembly module reproduces a block. A software change or expiry requires reassessment. A correct balance alone cannot establish a recovery time.

## Reproduce from source

Use a clean sibling OCAF checkout at 2d81cee2c589a68dad1d71aa5056643628b40e0f, Node 22 and Rust 1.85.1 with wasm32-unknown-unknown. From the Latinum root run the following.

```sh
make -C ../ocaf build
node showcase/build.mjs ../ocaf /tmp/Latinum.html
```

The builder pins the compiled module, replay profile, synthetic case and contexts by SHA-256. It checks the Allium source digests and cross-checks the examples against the lesson manifest. See [the workflow](../.github/workflows/showcase.yml) for the browser test and exact build. The generated file includes OCAF's MIT notice. The interactive presentation and two capture illustrations are specific to this project.

For an isolated replica, RabbitMQ and the three emulator profiles see [the local stack](../local/README.md). The offline lab never contacts those services.
