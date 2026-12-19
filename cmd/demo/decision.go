package main

import (
	"context"
	"fmt"
	"net"
	"sync"

	"github.com/tetratelabs/wazero/api"
)

// Keep the current stage per synthetic operation. A rejected or malformed
// transition never advances the workflow.
type session struct {
	ctx    context.Context
	decide *decisionHandle
	state  [3]uint64
}

func (s *session) advance(model, event, facts uint64) {
	if model >= uint64(len(s.state)) {
		panic("unknown model")
	}
	previous := s.state[model]
	result := s.decide.call(s.ctx, model, previous, event, facts)
	if result>>8 != 1 {
		panic(fmt.Sprintf("transition refused model=%d state=%d event=%d", model, previous, event))
	}
	s.state[model] = result & 255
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

// Session copies share the function and its lock, but own their stage arrays.
type decisionHandle struct {
	mu sync.Mutex
	fn api.Function
}

func (d *decisionHandle) call(ctx context.Context, model, previous, event, facts uint64) uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	result := must(d.fn.Call(ctx, model, previous, event, facts))
	if len(result) != 1 {
		panic("expected one decision result")
	}
	// Keep the runtime's result slice inside the critical section.
	return result[0]
}
