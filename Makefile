# The sandbox is disposable. No target accepts a live endpoint.
.PHONY: up demo verify chaos evidence down preview dist
export PROVIDER
up demo verify chaos evidence down dist:
	@bash local/preview.sh $@

preview:
	@set -eu; bash local/preview.sh up; trap 'bash local/preview.sh down' EXIT; \
	for step in demo verify chaos evidence; do bash local/preview.sh $$step; done; \
	trap - EXIT; bash local/preview.sh down
