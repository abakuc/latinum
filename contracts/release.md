# Latinum release contract

A milestone decision covers a particular candidate, environment and set of
claims. Each subsequent milestone produces a new packet. A pass for M3 stands
on its own even when M4–M7 have no results. A later change cannot inherit a
verdict for an earlier binary. Keep the failed attempt and the first divergent
observation when a candidate changes.

## Decision record

Seal one read-only archive per attempt outside Git. Record the archive SHA-256
and retention location in a separate review record. Preserve the original
packet when adding a review, reassessment or superseding attempt. The packet
index must bind the following inputs by digest.

* Milestone, scope, intended release class, Git commit and tree, built artifact
  digests, build inputs, dependencies and provenance.
* Accepted specification revision, exact sources, initial states, tool versions,
  controls and proofs. Map each supported operation to implementation comparisons.
* Evaluator identity and admission, independent driver and observer builds,
  environment inventory, provider, schedule, seed and namespace.
* Raw observations, expected and observed outcomes, first failure, denial and
  cleanup receipts, limitations and unresolved discrepancies.
* Per-gate outcome and evidence references. The separate decision records the
  reviewer, authority, time, packet digest, scope and disposition.

Use **pass** for complete positive evidence, **fail** for a demonstrated
violation and **unknown** for missing or untrusted evidence. A gate outside
a milestone is **deferred** with a reason. Preserve a demonstrated failure
when another required observation is absent. A required gate needs a pass.
Candidate CI cannot assert evaluator independence or grant release authority.

## Gates

| Gate | Evidence required |
| --- | --- |
| G1 Behaviour | Executable conformance for each supported operation with specification and negative control references. |
| G2 Independence | An admitted operator-controlled Holodeck observer sees raw effects outside candidate control. Reject evidence substitution. |
| G3 Recovery | Every required failure preserves financial invariants and recovery. Faulty candidates fail for the specified reasons. |
| G4 Portability | The same contracts and independent observations hold on every declared provider profile. |
| G5 Security | Verify authentication, current authorisation and tenant boundaries under revocation, policy changes and concurrent actions. |
| G6 Distribution | Clean-host installation, persistence, upgrade, rollback, restore and teardown are reproducible. |
| G7 Provenance | Trace source ownership, dependencies, toolchain, environment, builds and retained artifacts. |
| G8 Release | Explicit review and qualification decision bind the exact versioned artifact, packet digest, support scope and limitations. |

## Milestone boundaries

| Milestone | Required scope |
| --- | --- |
| M3 | G1–G4 for the [frozen recovery profile](m3.md), G5 for its isolation cases and G7 for its evidence chain. G6 and G8 deferred. |
| M4 | G1 and G3 for financial operations. Trace self-service accounts and ledgers, versioned templates, reconciliation and exceptions first. Extend to FX, recurring and bulk transfers and reporting. |
| M5 | G1–G5 for a versionless headless API, identical retry and recovery semantics and durable provider storage. No UI, sandbox, PostgreSQL beside the provider store (see [specs/postgres](../specs/postgres/README.md)) or separate operational database dependency. |
| M6 | G1–G5 for Dex, Cedar, passkeys, approval and limits. Revoke identities during approval, race votes, change policy and cross tenant boundaries. |
| M7 | G1–G7 for the assembled local product on clean machines. Exercise real TigerBeetle and RabbitMQ, persistent provider data, local identity, a bank simulator and web console. |

G7 applies to every packet. For M7, exercise the target interface
`make up PROVIDER=aws`, `make demo`, `make verify`, `make chaos`,
`make evidence`, `make down` and repeat with cloudflare, gcp and postgres. These are
acceptance targets. The current [launcher](../local/connected.md) is separate.

A **developer preview** requires G1–G8 for the advertised local scope.
Publish limitations with the artifact. Exclude live integrations, production
support and production claims. Optional desktop, terminal and Gooey qualification
can follow the initial web release. A **production release** requires a separate
G1–G8 decision for the deployed environments, operational recovery objectives,
access controls and support commitments. No local result authorises deployment.

Keep financial correctness, reconciliation and security in the open edition.
Managed operations, continuing qualification, retained evidence, integrations
and contractual support can be offered separately.

## Mandatory operation without a business package

G1, G4 and G6 require a standalone financial host built and exercised from a
clean checkout with the entire business package tree absent. Run it with
an empty package registry and no sandbox, client assets or embedded business
resolver. Register an empty ledger and explicit accounts, perform a separately
authorised transfer, inspect posted and pending totals, restart and reconcile
without writes. Repeat on every advertised provider. Test denied and
incomplete reads, historical recovery and preservation of financial records
after removal. Retain the build dependency list, observed engine and store
effects and negative controls. A library build alone cannot satisfy this
requirement. Apply it to M5, M7 and release decisions. Preserve frozen M3
subjects and the existing sandbox as separate comparisons.
