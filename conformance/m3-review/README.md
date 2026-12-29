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

Use the [claim and observation map](claims.md) to separate transfer recovery from the wider programme.

An authorised reviewer outside the implementation team should record both revisions, the inventory digest, reviewer identity, procedure, findings, limitations and recommendation. Inspect the model and initial state together. For each claim record the specification clause, required independent observation, evidence reference and any missing evidence.

| Question | Required distinction |
|---|---|
| Does retry preserve the exact transfer intent? | Compare stable identity and immutable fields separately from end balances. |
| Is the projection applied once? | Distinguish durable inbox and effect records from message delivery counts. |
| Does the evidence bind the right workload? | Keep each profile and schedule tied to its candidate, observer and cleanup record. |
| What remains unobserved? | Record missing or stale evidence as unknown, including a missing independent witness. |

Keep review files in maintainer-controlled storage. Verify stored bytes before issuing a receipt. A checksum proves byte agreement with a trusted input digest only. This fixture includes no reviewer identity, financial observations, approval or qualification.

Report the [recovery scope](https://github.com/abakuc/latinum/issues/1) separately from the [programme scope](https://github.com/abakuc/latinum/issues/31). These nine inputs cannot establish all 27 observations in the [M3 profile](../../contracts/m3.md) or qualify the broader programme.

## Compare the retry repair offline

A reviewer with an independently reviewed copy of this tool can prepare the
original inputs and a separate repair supplement from a full local Git clone.
From the root with Go 1.27.4 and Git installed, run

```sh
export GOPROXY=off GOTOOLCHAIN=local
out=$(go run ./conformance/m3-review export)
go run ./conformance/m3-review verify "$out"
printf '%s\n' "$out"
```

The exporter reads Git blobs without fetching. It never executes either
workload. Move the directory to a trusted review machine and run the same
verify command against its new path. Verification needs only the reviewed
binary and the transferred directory. Keep the directory private and
unchanged during verification. Use separate trusted copies of both index
digests. The two files at the root are

| Index | SHA-256 | Scope |
| --- | --- | --- |
| inputs.sha256 | `52d00f2dbd66a152acf9bf2c3be37bfe271ce90d2572b47374f4a66d6927f6ce` | Original nine frozen files |
| repair.sha256 | `7ac9092346916babe321df44ca9b3a8a7095126e9e5b954a0057b9032fa706d8` | Thirteen files for the [retry repair](https://github.com/abakuc/latinum/commit/fb512c94a36064b493fe7c2faa13894c8e2f78eb) |

Compare decision.go, main.go, readiness.go and replay.go under both
revision directories. Review the added retry_test.go against the
[M3 profile](../../contracts/m3.md). The repair supplement includes the
repair revision's schedule, local proof inventory and release and recovery
contracts. It omits unchanged implementation files and build artifacts.
Keep findings outside the input directory and bind each finding to its
revision and index. A match cannot establish a passing test, an independent
observation, reviewer authority or the broader scoped programme in #31.

## Missing review inputs

For an otherwise intact directory, verification fails and lists every absent
input in lexical order using the embedded inventory paths. The revision is
part of each path, so two copies of a proof inventory remain distinguishable.
A changed file, unexpected entry or read error still stops verification
separately. A matching proof inventory does not reproduce a proof.
