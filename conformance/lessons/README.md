# Compare the lesson contracts

See the [numbered cases](../../specs/tigerlings/README.md). Each hosted run starts a fresh, disposable single replica. The numbered checks run in order. Some lessons build on earlier fixtures, including account history for 012–016. The first failure stops the sequence. The workflow requires a pass for each ID from 000 through 033 and checks container removal.

Run `go test ./conformance/lessons` to check the exercise inventory. This skips the live comparisons. Use the Lesson comparisons workflow on a disposable hosted runner for those. Its container uses loopback only and two read-only binary mounts. The seccomp exception permits io_uring. Never point this suite at an existing cluster.

The archive checksum and version check belong to the harness. The client checks the configured cluster before connecting, maps currencies and codes, separates batch types, converts decimals and matches correction references. These refusals do not imply server enforcement. The SDK enforces request size. The other ledger checks use server results, reads and balances. The timeout cases poll pending amounts with a bounded wait.

These original synthetic scenarios sample the specified behaviour. They do not run the tutorial scripts, establish model refinement, test a production deployment or qualify a release.
