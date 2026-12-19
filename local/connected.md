# Connected ledger sandbox

Use a disposable Linux x86-64 machine with io_uring, a C compiler, Bash, curl, unzip, Go 1.27.4, Node 22.23.3 and Rust 1.85.1 with wasm32-unknown-unknown. Keep at least 2 GiB free for the development replica. Run from the Latinum root.

    ./latinum

The launcher builds the Go sender, terminal and approval comparison, verifies the pinned TigerBeetle archive and starts the browser gateway and a single development replica. Wait for **sandbox ready** and open http://localhost:8791. The default private directory is ~/.latinum-sandbox. Use the same directory on restart. Stop with Ctrl+C. A new directory starts a separate lab. Never reuse an old comparison database or use real account data.

## Who does what?

The [initial directory](../config.yml) defines the synthetic team. The example uses five people with three roles.

| Role | Default people | Responsibility |
| --- | --- | --- |
| Administrator | Zek and Ishka | One configures and tests sign-in. Another activates it. Neither can request or approve payments. |
| Payment operator | Quark | Requests a payment and can cancel it before release. |
| Reviewer | Rom and Nog | Independently approve or reject a request. Two approvals are required from £50 of cumulative spend. |

Set IDs and roles in config.yml before first launch. Display names can change on restart. Invitation keys stay fixed (Zek = owner, Ishka = deputy, Quark = alice, Rom = bob, Nog = carol). Each workspace needs at least two admins, one payment operator and two reviewers, with one role per ID and at most 64 people. Use lowercase letters, digits and hyphens for IDs. The two supported ledgers are north/gbp and south/gbp. You can omit a workspace or replace its shared YAML list with a separate team. The public selector contains synthetic names only. Keep passkeys, invitations and provider secrets out of YAML.

The first launch saves this directory in SQLite. Existing pre-seed databases retain their original assignments. A changed seed cannot silently reassign anyone’s credentials, votes or payments. To try another team without touching the existing sandbox, run `LATINUM_CONFIG=other.yml ./latinum ~/.latinum-other`.

## From invitation to settlement

1. Follow [the local passkey or Work setup](../comparison/README.md) in separate browser profiles. Invitations are in the new private directory. Use North Treasury for all five default people. Open First visit and enter the invitation matching each selected ID before signing in. Select the local passkey directory unless the operator installed a Work configuration. Zek drafts and tests the mapping. Ishka activates it. Sign in again.
2. Quark submits operation `one` for `60.00` GBP with payee reference `supplier`. Every label refers to the same fixed beneficiary. The sandbox starts each tenant with £10,000 in escrow. Rom and Nog independently review the same seal and approve with their own passkeys.
3. The final vote releases the instruction. The sender checks the committed votes, charge, seal and rolling limit. It reserves £60 and posts the matched reservation. Refresh to see £9,940 in escrow and £60 received. A release alone cannot confirm settlement. When a snapshot is unavailable, refresh using the same operation ID. Never create a replacement ID to resolve an unknown outcome.
4. Select **Pair read-only viewer**. Run one of the following and enter the one-use code within 30 seconds. Use a new code for each snapshot. The desktop needs the [separate Zig build](../apps/workstation/README.md).

       ~/.latinum-sandbox/bin/terminal
       ~/.latinum-sandbox/bin/terminal --workstation ./apps/workstation/zig-out/bin/latinum-workstation

The terminal prints the complete snapshot. Filter by reference or payee and type `/quit` to exit. The native viewer pages through up to 64 settlements with J and K. A larger snapshot requires the terminal. Both are read-only. The browser retains the passkey ceremonies. All three consume the [same API](../contracts/openapi/sandbox.yaml).

## Assurance boundary

The browser gateway uses local synthetic identity fixtures and SQLite. Only the trusted host can supply a scope to the private Go socket. A viewer code is tied to the current browser session and consumed on first use. The ledger read requires the latest scope revision and a comparison no more than five seconds old. The digest identifies a snapshot without its poll time. It is neither a signature nor an independent audit.

The worker looks up deterministic reservation and settlement IDs, checks every immutable field and compares the funding, escrow and beneficiary accounts including pending balances. It scans the complete scope on each poll. This is deliberately bounded lab behaviour. A missing replica with a populated send journal fails closed. A failed comparison or unavailable replica must be investigated before reuse.

The connected browser test exercises a synthetic signed OIDC issuer and virtual authenticators, two real TigerBeetle account sets, process replacement, denied cross-scope lookup, keyboard pairing, code replay and automated accessibility checks. Go tests inject lost replies for both legs and corrupt release records. The separate three-provider rig covers Dex, emulated storage and RabbitMQ CDC. The connected sender does not use those stores or a live Alcove deployment. Do not expose this loopback lab to untrusted local users or networks.
