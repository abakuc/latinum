.PHONY: verify
verify:
	@set -eu; \
	dir=$$(mktemp -d); trap 'rm -r "$$dir"' EXIT; \
	go mod download github.com/abakuc/katra; \
	go mod verify; \
	src=$$(go list -mod=readonly -m -f '{{.Dir}}' github.com/abakuc/katra); \
	test -n "$$src"; \
	cargo +1.85.1 build --locked --release --target wasm32-unknown-unknown --manifest-path "$$src/Cargo.toml" --target-dir "$$dir"; \
	KATRA_WASM="$$dir/wasm32-unknown-unknown/release/katra.wasm" go test -mod=readonly -race -count=1 -v ./...
