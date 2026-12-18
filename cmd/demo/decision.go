package main

import (
	"context"
	"fmt"
	"net"

	"github.com/tetratelabs/wazero/api"
)

// Keep the current stage per synthetic operation. A rejected or malformed
// transition never advances the workflow.
type session struct {
	ctx    context.Context
	decide api.Function
	state  [3]uint64
}

func (s *session) advance(model, event, facts uint64) {
	if model >= uint64(len(s.state)) {
		panic("unknown model")
	}
	previous := s.state[model]
	result := must(s.decide.Call(s.ctx, model, previous, event, facts))
	if len(result) != 1 || result[0]>>8 != 1 {
		panic(fmt.Sprintf("transition refused model=%d state=%d event=%d", model, previous, event))
	}
	s.state[model] = result[0] & 255
}
func loopbackOnly() bool {
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) == 0 {
		return false
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback == 0 {
			return false
		}
	}
	return true
}
