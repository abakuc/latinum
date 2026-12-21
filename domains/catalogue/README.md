# Offline customer catalogue

Parse accepts a single bounded YAML document using the versioned
[escrow](../escrow/example.yaml) and [marketplace](../marketplace/example.yaml)
shapes. Supported fields are strings with optional required presence.
Cardinality constrains the maximum number of edges on either side of a
typed relationship. Nodes may be isolated. Names are identifiers, never
commands or paths. Treat field values as untrusted display text.

The operator supplies a confirmed scope, reviewed binding and current policy
decisions. A Registry retains exact bytes per scope, name and version in
memory. Replacing or removing a selection invalidates proposals for that
generation. Export checks scope and retained digest. Project intersects the
two caller-provided decisions and checks the entire graph before returning
account template proposals. No account creation, posting, tenant membership
change or authorisation follows from a graph. No package is loaded by default.

Run `go test -race ./domains/catalogue`. These are implementation comparisons.
The registry has process lifetime. Never persist its generation as an approval
or treat a caller-supplied boolean as authentication. Durable binding, policy
and approval integration, recovery after process loss, client navigation and
independent package qualification remain separate work.
