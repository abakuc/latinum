# Island lifecycle comparison

Use the public gohtmxelm v1.0.0 browser broker in a disposable comparison of the existing signed-in journeys. Keep the headless build, server policy, desktop host and ledger contracts unchanged. No asset CDN or new browser privileges.

A signed-in window has one workspace and at most one statement. Keep each host stable and give every mount a fresh identity. Pass scoped financial snapshots via memory only. No snapshot, financial command or credentials may enter broker state, HTML props, replay buffers or history. Only a mounted workspace in the same authenticated context, or its current statement, can invoke a local action. The server independently validates every request. Tear down subscriptions and broker entries before replacing a view, changing identity or returning to login.

Compare repeated scans and statement tab replacements, one visible table per host, empty broker state, and zero mounted apps after a workspace switch without navigation. Reuse the production comparison journeys for passkeys, posting, evidence, accessibility, paging and session recovery. These are implementation checks only.

## Read-only account slice

Use a digest-pinned public UI snapshot. Run the same Elm projection and native drawer in both shells. Request only the selected account from a same-origin fragment endpoint using HTMX. Require the existing cookie, current context and exact observation digest and revision. Recheck scope after the ledger read. Render escaped semantic HTML in Go with templ, with exact scaled integer amounts. Prevent history, script execution and stale swaps, including after switching tabs. A refused view must never reuse another account's fields.

Refresh on a session-scoped event stream carrying invalidations only. Revalidate the session while streaming. A reconnect or notification reads current state through the existing API, without repeating commands. Retain bounded polling for delayed settlement or unavailable streams. Compare lifecycle, stale updates, session expiry, tampered requests, rendering and latency against the previous workspace. No change to server authorisation, model semantics or release status.

In each connected profile, observe the statement after its host drawer
has completed width expansion. Record page number, row count and navigation
availability only. A single pointer activation must expose the two remaining
rows and disable Next. Keyboard navigation back and forward must reproduce
the same two pages without loss, duplication or reordering. Preserve the
existing search, date and page-size checks. Retain partial observations on
failure. Do not retry the click or infer the cause of an earlier timeout.
