# Shared browser and desktop components

Latinum consumes the [Abakuc Design System 0.3.0 candidate](https://github.com/abakuc/design-system/tree/824599683d767aed2e6ee5f09d4f273e5d341132/components) through comparison/vendor/design-system. Both windows use the same native dialog controls, Elm grid, date filters, pager, host lifecycle and request guards. The shared surface, Katagami fonts, exact decimal parser and account picker are local. Latinum owns permissions, limits and row actions. No private assets, CDN or package registry credentials are required.

The [public broker](https://github.com/nkhine/gohtmxelm/tree/b450b7104017ca36c6768f3e290d9f2c01f37477) owns a stable host around each Elm view. Flags travel in memory. The application keeps financial commands and snapshots out of DOM props, shared broker state and event replay. A closing tab unsubscribes and unregisters its instance. A workspace switch signs out before mounting another ledger.

## One rendering owner per region

- The workspace and statement grids use Elm. Search, UTC intervals, row count, selection and page index remain local to the view. Opening the drawer preserves the underlying grid.
- The Details tab uses a single read-only HTMX 2.0.11 request. The existing gateway checks the session and evidence, reads the ledger and passes only the selected account and display inputs to a Go templ renderer over stdin. It checks access and revision again before returning HTML. The browser checks the current target and digest before swapping. Scripts, expression evaluation and HTMX history snapshots are disabled.
- The Node comparison gateway sends empty SSE invalidations on revision changes. The client reads current authenticated state after a notification or reconnect. Periodic reads still detect settlement at an unchanged revision. The stream has no command channel or financial payload.
- The existing passkey flow handles operations and approvals. No financial form is posted through HTMX. Datastar and canvas runtimes are not needed for these regions.

The extra account request buys a fresh server check at inspection time. Keep it scoped to details. Replacing the large tables or the financial forms needs separate evidence of a benefit.

## Reproducing the checks

Run the [connected sandbox build](connected.md), then run the browser and desktop comparisons in the [console workflow](../.github/workflows/approval.yml) with the server stopped. Use disposable synthetic data. The [contract](../contracts/ui/islands.md) covers registry cleanup, repeated scans, drawer replacement, late replies and invalidations. These are implementation checks. They do not measure garbage collection, establish production performance or replace server qualification.

To update the snapshot, verify the design-system release ZIP checksum and manifest, copy the full dist tree, update MANIFEST.sha256 and record the source commit in REVISION. Latinum consumes the components only. The MIT broker and its notice are pinned separately in islands.test.mjs. Regenerate the account renderer from the repository root with `go run github.com/a-h/templ/cmd/templ@v0.3.1020 generate -path comparison/detail`. Commit the generated Go file so normal builds need no generator.
