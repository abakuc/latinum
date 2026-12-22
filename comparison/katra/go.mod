module github.com/abakuc/latinum/comparison/katra

go 1.27.1

require (
	github.com/abakuc/katra v0.0.0-20261222211400-363cfa069a5b
	github.com/abakuc/latinum v0.0.0
	github.com/cedar-policy/cedar-go v1.9.4
)

require (
	github.com/go-json-experiment/json v1.27.2 // indirect
	github.com/tetratelabs/wazero v1.9.0 // indirect
	golang.org/x/exp v0.0.0-20220921023135-46d9e7742f1e // indirect
)

replace github.com/abakuc/latinum => ../..
