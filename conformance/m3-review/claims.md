# Which claims can the recovery packet support?

Use this map with the [offline inventories](README.md) for
[review #43](https://github.com/abakuc/latinum/issues/43). It describes the
questions a reviewer can investigate. Neither inventory contains independent
financial observations. All operational outcomes start **unknown**.

## Identify the subject before comparing evidence

| Source | What a reviewer can inspect | Limit |
| --- | --- | --- |
| [Contract da2ec756](https://github.com/abakuc/latinum/tree/da2ec7562c4e15ec09f2050507528c5bcff5321c/specs) | The first inventory includes the contract and three Allium models with their initial states. | A guard assumes its inputs were classified correctly. The host must establish those facts. |
| [Original 9361b961](https://github.com/abakuc/latinum/tree/9361b961991306ef1d0b86d860b81d23bf634578) | The first inventory adds the fault schedule and proof manifest. The supplement supplies four original source files. In `cmd/demo/decision.go` a session calls the Wasm function directly. | A manifest lists proof inputs. It contains no independent execution result for the workload. |
| [Repair fb512c94](https://github.com/abakuc/latinum/tree/fb512c94a36064b493fe7c2faa13894c8e2f78eb) | The supplement includes the corresponding four files, retry test, schedule, proof manifest and two contracts. Session copies share a `decisionHandle` lock and copy out the scalar result while holding it. | Inspect `TestRetryDecision` for overlapping store reservations, exclusive function calls and rejection of the changed amount. A synthetic test cannot establish a ledger effect. |

The supplement spans **both** workloads. Check each path's revision before
attributing a result. Keep the original failure, the repair and any interrupted
attempts separately. Compare the first divergent event under the same driver,
environment, seed and schedule. A setup error cannot demonstrate detection of
a financial defect.

## Recovery of one transfer under [#1](https://github.com/abakuc/latinum/issues/1)

Use the [M3 profile](../../contracts/m3.md) for the nine schedules in each of
AWS Floci, Cloudflare Miniflare and GCP Floci. Record 27 distinct cells per
subject. The rows below group the observations by the fact they establish.

| Contract and model | Schedule | Evidence to obtain independently | What would invalidate the claim |
| --- | --- | --- | --- |
| Submission, Reserve and Submit | before-send | Read durable intent, audit and uncertain state before the first network write. Confirm blocked send, process death and restart. | A send precedes durable intent, or the process never died. |
| Submission, Retry, Confirm and Decline | before-send and lost-reply | For lost-reply observe the posting before suppressing the response. In both races compare the reserved ID and every immutable field across two retries. Check a conflict on changing the amount and one terminal result with audit and outbox. | Fresh retry ID despite balanced totals, changed payload accepted, or ambiguous result recorded as declined. |
| CDC and recovery, Receive and Commit | before-commit | Observe broker interruption, bridge restart, death before local commit, redelivery and a durable inbox, projection and audit transaction. | Missing inbox or acknowledgement before durable handling. |
| CDC and recovery, Redeliver, Acknowledge and Replay | after-commit | Establish commit before death and death before acknowledgement. Compare the scoped event key and payload on redelivery. In both consumer schedules replay identical, older and conflicting data. | Second effect, regressed snapshot, overwritten receipt or missing durable conflict. |
| Local isolation and provider contracts, Prepare and Launch | missing-binding, stale-credentials and prohibited-target | Check readiness and authentication separately. Observe refusal using an isolated sink. Keep all live endpoints unreachable. | Outage mistaken for credential rejection, attempted egress or changed financial state. |
| Authority and representation, CDC and recovery | wrong-tenant and malformed | Compare trusted account and tenant mappings, disposition and before/after records in both scopes. | Foreign mutation, successful handling of invalid input or lost quarantine record where required. |

For each recovery cell, enumerate ledger IDs after the funding baseline.
Reconcile one transfer of 2500 against balances of 7500 and 2500 in fixture
units and one projection effect. For denial cells verify an unchanged financial
baseline. Keep broker ordering evidence separate from application logs.

For every cell, retain the input and driver digests, namespace, journal,
observer identity, failure records and cleanup inventory. A substituted
driver, altered input, absent journal or residual volume blocks reliance on
that cell. The isolation model's Stop transition alone cannot establish
resource absence.

## Additional evidence for [#31](https://github.com/abakuc/latinum/issues/31)

The [transfer programme](../../contracts/programme.md) is outside the two
inventories. Bind a separate programme revision and collect the following
observations before drawing conclusions about this wider scope.

| Clause | Observation | Counterexample to check |
| --- | --- | --- |
| M1.1–3, M1.5–6 | Compare ledger directory, scoped accounts, scale-seven postings, template revision, metadata and reference from side-effect-free preview through approval and settlement. | Reuse approval after changing an account or posting, or accept unsupported precision. |
| M1.4, M1.8 | Read all linked legs directly after interruption. Compare stable leg IDs and scoped transfer keys before retry. | Retry a partial match or accept a changed transfer under the original key. |
| M1.7 | Reconcile concurrent refunds and reversal to the released original by credited account. | Separate legs each pass a limit while their sum exceeds the account's credit. |
| M1.9 | Compare statements and trial balance at one scope revision with funding and both sides of every ledger posting. | Balanced totals conceal a missing pair of entries. |
| M2.1–4 | Trace real broker delivery to conditional writes, audit, readback, cleanup and the displayed transfer evidence for each disposable store. | A duplicate changes state twice or a local result is displayed as independent. |

Keep separate findings for each issue. For each observation record its
subject, clause, provider, schedule, source, custodian, evidence digest,
control result, limitations and any missing inputs. An independently
designated reviewer retains the findings outside the exported directory.
A receipt for stored files alone cannot resolve either financial question.
