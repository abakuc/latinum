package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sync/atomic"
	"time"
)

// Trial only, never merge. One request runs at a time under the writer lock.
var lapAt time.Time
var laps map[string]int64
var storeCalls, storeNs atomic.Int64

func lapStart() {
	lapAt, laps = time.Now(), map[string]int64{}
	storeCalls.Store(0)
	storeNs.Store(0)
}
func lap(name string) {
	now := time.Now()
	laps[name] += now.Sub(lapAt).Microseconds()
	lapAt = now
}
func lapStore(name string) {
	laps[name+"StoreUs"] = storeNs.Swap(0) / 1000
	laps[name+"Reads"] = storeCalls.Swap(0)
}
func lapPrint(e entry, rows int) {
	b, _ := json.Marshal(laps)
	fmt.Fprintf(os.Stderr, "LAP {\"kind\":%q,\"rows\":%d,\"us\":%s}\n", e.Kind, rows, b)
}

var lapRows int
