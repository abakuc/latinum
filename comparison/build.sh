#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
cargo +1.85.1 build --manifest-path core/Cargo.toml --locked --release --target wasm32-unknown-unknown
cp core/target/wasm32-unknown-unknown/release/latinum_decisions.wasm comparison/decisions.wasm
go build -trimpath -o comparison/check ./comparison/runner
