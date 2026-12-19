package detail

import (
	"strings"
	"testing"
)

func TestAccount(t *testing.T) {
	const input = `{"currency":"EUR","scale":7,"asOf":1740000000000,"available":"0","account":{"address":"escrow","type":"<script>","normal":"credit","id":"42","debits":"1000","credits":"0","debitsPending":"340282366920938463463374607431768211455","creditsPending":"0"}}`
	var out strings.Builder
	if err := Render(strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"−EUR 0.0001", "EUR 34,028,236,692,093,846,346,337,460,743,176.8211455", "&lt;script&gt;", "EUR 0.00", "42"} {
		if !strings.Contains(out.String(), v) {
			t.Errorf("missing %s in %s", v, out.String())
		}
	}
	if strings.Contains(out.String(), "<script>") {
		t.Fatal("unescaped")
	}
	for _, bad := range []string{"1.0", "-1", "01", "1e4", "340282366920938463463374607431768211456"} {
		out.Reset()
		if Render(strings.NewReader(strings.Replace(input, "1000", bad, 1)), &out) == nil || out.Len() != 0 {
			t.Errorf("accepted %s", bad)
		}
	}
}
