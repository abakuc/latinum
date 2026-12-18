# Decision interface

Build with Rust 1.85.1. Run `cargo test --locked` here, then `cargo build --release --locked --target wasm32-unknown-unknown`. The host loads the Wasm module through wazero.

| Model | Number | State evidence bits from least significant to most significant | Stage order |
|---|---:|---|---|
| submission | 0 | bound, stable, confirmed | fresh, reserved, uncertain, posted, rejected |
| delivery | 1 | valid, stored, once | waiting, received, committed, acknowledged |
| isolation | 2 | isolated, synthetic, ready | offline, prepared, running |

The low three bits encode evidence. Shift the zero-based stage number left three bits. Events are zero-based in the corresponding Allium surface order. Input bit zero is the first argument, bit one the second. True is one.

Call `decide(model, state, event, facts)` with a canonical reachable state. A negative result is invalid. Bit 8 means accepted. The low byte is the resulting state. Refused transitions leave it unchanged. Never let an API caller set the facts.

The comparison entry point `transition` also accepts unreachable pre-states. Each line of tests/transitions.txt contains the four integer arguments and the expected result for one row from the approved finite models. The SHA-256 of this fixture is `a3ef86e82653c89b68a03541e4299082dab6e7942793131cb80e80aaa5782516`. Retain the fixture across implementation changes. Replacing the model or oracle requires separate review.
