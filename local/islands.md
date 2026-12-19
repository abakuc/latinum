# Browser and desktop island trial

**Recommendation** Use the public [gohtmxelm v1.0.0 broker](https://github.com/nkhine/gohtmxelm/tree/b450b7104017ca36c6768f3e290d9f2c01f37477) for the lifecycle of Elm islands. Use one rendering owner per subtree. Keep financial operations on the existing authenticated API. Adding the broker alone increases the amount of glue code. It pays off when fragments can be replaced independently across screens.

## Implemented in this trial

The shared browser and Linux desktop load one local, unmodified MIT browser asset. The Go module and the other runtimes are unnecessary for this comparison. The existing Node comparison gateway still serves the shell and JSON. The desktop still uses the same loopback origin. No dependency is added to the headless ledger.

The stable host is owned by the broker. The Elm view owns only its child. The host adapter passes the initial snapshot in memory and keeps the existing typed command and receive ports. The broker receives no financial payloads. A fresh mount ID prevents late mutation cleanup of a previous host from removing its replacement. Before replacing a subtree the adapter unsubscribes, unregisters and drops the record. Only connected, current hosts in the same session can dispatch. These checks do not confer server permission.

The [comparison contract](../contracts/ui/islands.md) covers the workspace and a second statement instance. Run the connected browser and desktop journeys in the [console workflow](../.github/workflows/approval.yml). The team test repeats scans and tab changes, inspects broker registries, closes the drawer and switches workspace without reloading. This checks registry cleanup, not garbage collection or a heap bound.

## Proposed next slice

Start with read-only account details. Keep the existing URL, same-origin session, focus behaviour and statement controls. A Go renderer using templ can produce an escaped fragment from an authorised projection behind the existing gateway. Use the same access and session checks as the JSON route. Avoid introducing another session store or passing credentials to a second public service.

| Owner | Boundary |
| --- | --- |
| HTMX 2.0.11 | Request a read-only details fragment into a dedicated drawer target. Disable history snapshots, inline evaluation and fragment scripts. Never target the Elm workspace or replace a dirty form. |
| Elm | Keep table filters, pagination and date ranges together. Preserve their state while the drawer is open. Mount a fresh statement after the fragment settles. |
| Browser adapter | Own focus, WebAuthn and port wiring. Check the context, drawer request sequence and current revision before accepting a response. Drop delayed responses after sign-out, ledger change, drawer close or newer selection. |
| API | Authorise reads and commands. Validate exact amounts, previews, approvals and idempotency. A 401 invalidates the view. Never automatically repeat a financial command. |
| SSE, later | Send scoped invalidations only. Re-read authenticated state after reconnect. Close streams on identity change. Never replay account data through a global broker. |
| Datastar and IMUI, optional | Only add for a separate local projection or a canvas with a keyboard-accessible HTML equivalent. Neither owns a financial form or an Elm table. |

Before replacing the current drawer, compare its server and client versions on the same ledger. Exercise delayed responses after sign-out, cross-ledger switches, failed authentication, hostile labels, repeated swaps, keyboard focus and back navigation. Measure transferred bytes, latency, retained instances and handwritten code. Keep the existing drawer if the new path adds complexity without a measurable benefit.

## Supply chain

Upstream commit b450b7104017ca36c6768f3e290d9f2c01f37477. The runtime comes from runtime/gohtmxelm-broker.js and the accompanying notice from LICENSE. Verify the vendored files with the Node comparison tests. Recheck the public port and lifecycle behaviour on upgrade. No CDN is used.
