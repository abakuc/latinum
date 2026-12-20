# Reproduce the M3 review inputs

For a maintainer reviewing synthetic recovery, freeze the contract separately from the workload. A later retry repair needs its own review. Use a full Git clone with both revisions present. These commands run offline in Bash from the repository root. They read blobs without running code from either revision. Use a trusted copy of the following packet digest.

```sh
set -euo pipefail
contract=da2ec7562c4e15ec09f2050507528c5bcff5321c
candidate=9361b961991306ef1d0b86d860b81d23bf634578
list=conformance/m3-review/inputs.sha256
expected=52d00f2dbd66a152acf9bf2c3be37bfe271ce90d2572b47374f4a66d6927f6ce
printf '%s  %s\n' "$expected" "$list" | sha256sum -c -
out=$(mktemp -d)
for name in specs/contract.md specs/{delivery,isolation,submission}.{allium,initial.json}; do
  mkdir -p "$out/$contract/specs"
  git show "$contract:$name" > "$out/$contract/$name"
done
for name in conformance/rig.md proofs/local-verification-manifest.json; do
  mkdir -p "$out/$candidate/${name%/*}"
  git show "$candidate:$name" > "$out/$candidate/$name"
done
cp "$list" "$out/inputs.sha256"
(cd "$out" && sha256sum -c inputs.sha256)
printf 'Verified review inputs in %s\n' "$out"
```

Move the output directory to another machine. Independently obtain the expected digest and verify inputs.sha256 against it before running the nine checks again. In a disposable copy, append one byte to specs/submission.allium under the contract revision. Verification must fail even if the contract still parses. Replacing the inventory requires an independently accepted new digest.

## Independent review handoff

An authorised reviewer outside the implementation team should record both revisions, the inventory digest, reviewer identity, procedure, findings, limitations and recommendation. Inspect the model and initial state together. For each claim record the specification clause, required independent observation, evidence reference and any missing evidence.

| Question | Required distinction |
|---|---|
| Does retry preserve the exact transfer intent? | Compare stable identity and immutable fields separately from end balances. |
| Is the projection applied once? | Distinguish durable inbox and effect records from message delivery counts. |
| Does the evidence bind the right workload? | Keep each profile and schedule tied to its candidate, observer and cleanup record. |
| What remains unobserved? | Record missing or stale evidence as unknown, including a missing independent witness. |

Keep review files in maintainer-controlled storage. Verify stored bytes before issuing a receipt. A checksum proves byte agreement with a trusted input digest only. This fixture includes no reviewer identity, financial observations, approval or qualification.

Report the [recovery scope](https://github.com/abakuc/latinum/issues/1) separately from the [programme scope](https://github.com/abakuc/latinum/issues/31). These nine inputs cannot establish all 27 observations in the [M3 profile](../../contracts/m3.md) or qualify the broader programme.
