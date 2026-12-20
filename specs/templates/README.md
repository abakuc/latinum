# Transfer template revision proposal

This model covers one named instruction under [the transfer contract](../../contracts/programme.md) and [#54](https://github.com/abakuc/latinum/issues/54). The existing quick payment path stays separate. The API remains versionless.

## Catalogue and binding

Use a reviewed, build-pinned catalogue of closed resolvers. Each template has one current revision and any number of retained historical revisions. Key each immutable definition by template name and positive integer revision. Refuse duplicate keys, unknown resolvers, changed definitions under an existing key and ambiguous current selections. The first catalogue contains payment, split, refund and reversal at revision 1. No user script, force option, arbitrary formula or new payment permission is introduced.

A replacement becomes current for a scope at a serialised catalogue change after every writer can read both definitions. A writer without that catalogue must refuse new decisions. Do not roll back by reusing a retired revision. Retain every resolver required to reproduce stored releases. Preserve existing revision-one seals, retry identities, references and posting IDs.

| Event | Required facts |
| --- | --- |
| Preview | Published means the current definition is uniquely resolved for this authorised scope. Return the exact plan, template revision, quorum and digest without writing. |
| Submit | Current means the previewed revision is still current at admission. Exact means the validated request reproduces the preview including actor, scope, policy generation, reference, metadata, ordered whole-unit postings, amounts, account identities and required approvals. |
| Release | Recheck current and exact at each vote and at the durable release boundary, including current authority, approval policy, exposure and remaining refundable amounts. This model represents the final decision only. |
| Recover | Retained means the durable release, original definition, seal, approvals, historical limits and exact posting identities agree. Replay with that definition even after supersession. A missing definition or discrepancy stops dispatch and reconciliation. |

Supersession invalidates unsubmitted previews and prevents further votes on open instructions under the retired revision. Keep prior decisions visible and require a fresh preview and new instruction for replacement. An authorised identical retry reads its existing status without a new vote or release. Changed content conflicts. Recheck the original release using its historical revision before applying today's correction rules. Never rewrite prior postings.

## Comparisons required

Exercise all four templates through preview, submission, independent votes, release and restart. Switch revisions before submission, between votes, concurrently with release and after release. Exactly one order of release and supersession may win. Compare old seals and IDs with frozen revision-one examples. Remove a historical definition, change one field at a time and compare refused requests against the unchanged journal and ledger. Include competing refunds, outstanding reversal, duplicate retries and tenant isolation on all three disposable profiles.

The finite model records whether the last decision used a current, exact definition. It abstracts catalogue contents and changes as input facts. It checks one recovery observation. Repeated reads, ordering, identity checks, durable storage and financial effects require separate implementation evidence. The six controls remove each positive input guard independently.
