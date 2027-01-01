# Optional read-only pilot

The manual Abakuc read-only pilot runs two isolated jobs on main. Only the
observation job can request a GitHub OIDC identity. It runs the pinned OCAF
action on a GitHub-hosted runner without checking out Latinum. It has no
submission or approval scope. The separate recovery job replays a synthetic
RC-008 case, reproduces a block and requires reassessment for changed software.
No hosted proof service, independent review or free-plan entitlement follows.

After the reviewed binding is installed, maintainers set the Actions variable
ABAKUC_READ_BINDING to its identifier. Leave both inputs empty for discovery
and a public-key read. To request a signed observation of an existing record,
configure ABAKUC_RELEASE_PUBLIC_X from an independently authenticated public
key, then provide both tag and matching image digest. Missing evidence,
invalid signatures and refused access fail the observation. Never infer a
release approval from a successful run. Do not place tokens in variables.

Each observation requests one short-lived grant. Avoid automatic retries,
especially after quota refusal. Review job access in organisation security
and compare the run ID, attempt and commit. Revoke the binding to stop calls.
Neither job changes a release or updates a ledger.
