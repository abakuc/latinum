package migration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFormanceProfile(t *testing.T) {
	ctx := context.Background()
	raw, err := os.ReadFile("testdata/formance.json")
	if err != nil {
		t.Fatal(err)
	}
	const pin = "sha256:c362e9075af1ae3485a9341214479108e003c555053a1c241dd9784c42f07084"
	const tenant = "ferenginar"
	private := func() string {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	dir := private()
	in, err := NormalizeFormance(ctx, dir, tenant, pin, 3, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	again, err := NormalizeFormance(ctx, dir, tenant, pin, 3, bytes.NewReader(raw))
	if err != nil || !reflect.DeepEqual(in, again) {
		t.Fatal("unstable")
	}
	events := in.Snapshot.Events
	if len(events) != 3 || events[0].ID != "17:1" || !events[0].Linked || events[1].Linked || events[1].ID != "17:2" || events[2].ID != "18:1" || events[2].Amount != "1" || events[0].Amount != "900719925474099300000" || events[1].Amount != "100000" {
		t.Fatal(events)
	}
	retained := filepath.Join(dir, digest([]string{tenant, in.SourceID})[7:]+".raw")
	if b, err := os.ReadFile(retained); err != nil || !bytes.Equal(b, raw) {
		t.Fatal("source changed")
	}
	replayed := func() Result {
		data, _ := json.Marshal(in)
		r, err := Replay(ctx, dir, tenant, Pin(in.Snapshot, in.Financial, in.Business), bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	result := replayed()
	if result.Business != nil || result.Financial.Positions[1].Totals != (Totals{"100000", "900719925474099300000", "0", "0"}) {
		t.Fatal(result)
	}
	in.Business = &Business{Version: "v1", Labels: map[string]string{"shop": "Shop"}, Bindings: map[string]string{"seller:one": "shop"}}
	if withGraph := replayed(); !reflect.DeepEqual(result.Financial, withGraph.Financial) || len(withGraph.Unmapped) != 4 {
		t.Fatal("business mapping changed postings")
	}
	refuse := func(path string, data []byte, n int) {
		t.Helper()
		if _, err := NormalizeFormance(ctx, path, tenant, fmt.Sprintf("sha256:%x", sha256.Sum256(data)), n, bytes.NewReader(data)); err == nil {
			t.Fatal("accepted invalid source")
		}
	}
	refuse(dir, append(raw, ' '), 3)
	for _, tc := range [][2]string{
		{`"tenant":`, `"tenant":"ferenginar","tenant":`},
		{`"accounts":`, `"balance":100,"accounts":`},
		{`"postings":`, `"pending":true,"postings":`},
		{`"id":"18"`, `"id":"17"`},
		{`"amount":"10"`, `"amount":"11"`},
		{`"amount":"10"`, `"amount":"10.0"`},
		{`"amount":"1"`, `"amount":"` + strings.Repeat("9", 38) + `"`},
		{`"destination":"fee"`, `"destination":"lost"`},
		{`"asset":"EUR/8"`, `"asset":"EUR/7"`},
		{`"tenant":"ferenginar"`, `"tenant":"other"`},
	} {
		input := bytes.Replace(raw, []byte(tc[0]), []byte(tc[1]), 1)
		rejectDir := private()
		refuse(rejectDir, input, 3)
		if entries, e := os.ReadDir(rejectDir); e != nil || len(entries) != 0 {
			t.Fatal("published invalid input")
		}
	}
	refuse(private(), raw, 4)
	if _, err := NormalizeFormance(ctx, private(), tenant, pin, 3, bytes.NewReader(append(raw, ' '))); err == nil {
		t.Fatal("wrong pin")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NormalizeFormance(cancelled, private(), tenant, pin, 3, bytes.NewReader(raw)); err != context.Canceled {
		t.Fatal("interruption")
	}
	if err := os.WriteFile(retained, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	refuse(dir, raw, 3)
}
