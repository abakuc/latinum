// Package authority embeds the same Cedar policy exercised by conformance tests.
package authority

import _ "embed"

//go:embed transfer.cedar
var transfer string

func Transfer() string { return transfer }
