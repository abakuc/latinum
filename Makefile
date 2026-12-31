# The sandbox is disposable. No target accepts a live endpoint.
.PHONY: up demo verify chaos evidence down preview dist
export PROVIDER
up demo verify chaos evidence down dist:
	@bash local/preview.sh $@

preview:
	@set -eu; bash local/preview.sh up; trap 'bash local/preview.sh down' EXIT; \
	for step in demo verify chaos evidence; do bash local/preview.sh $$step; done; \
	trap - EXIT; bash local/preview.sh down

.PHONY: verify-energy
# Pass the compared offline trace from an independent checkout.
verify-energy:
	@set -eu; test -s "$(EV01_TRACE)" || { echo 'Set EV01_TRACE to the compared EV-01 trace'; exit 1; }; \
	d=$$(mktemp -d); trap 'rm -f "$$d/energy"; rmdir "$$d"' EXIT; \
	go build -o "$$d/energy" ./cmd/energy; \
	EV01_BINARY="$$d/energy" EV01_TRACE="$$(realpath "$(EV01_TRACE)")" go test -race -count=1 ./cmd/ledger ./domains/energy ./cmd/energy
