# Latinum contributor notes

## This repository

Read the README, relevant specifications and proof scope before changing behaviour.
Keep models, initial states, controls and conformance traces together. Maintain separate reviews for specification, implementation and release.
Use synthetic data only. Never import private code, operational identifiers or credentials.
Keep generated evidence outside Git. Distinguish model checks, implementation results and deployed observations.

## Commands

Run `git diff --check` before committing. Follow the proof instructions in proofs/README.md when working on finite contracts.
Run container tests only in disposable CI environments. No production access or new Python.
