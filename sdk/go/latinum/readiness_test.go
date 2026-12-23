package latinum

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestReadiness(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/consumer/ready.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"aws", "cloudflare", "gcp", "postgres"} {
		doc := strings.Replace(string(raw), "\"aws\"", "\""+p+"\"", 1)
		if CheckReadiness([]byte(doc), "fixture-one", p) != nil {
			t.Fatal(p)
		}
	}
	reject := func(v any) {
		t.Helper()
		b, e := json.Marshal(v)
		if e != nil || CheckReadiness(b, "fixture-one", "aws") == nil {
			t.Fatal("bad document admitted")
		}
	}
	read := func() Readiness {
		var r Readiness
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, key := range []string{"ledger", "broker", "store", "policy", "identity"} {
		r := read()
		r.Dependencies[key] = false
		reject(r)
	}
	for i := range read().Capabilities {
		r := read()
		r.Capabilities = append(r.Capabilities[:i], r.Capabilities[i+1:]...)
		reject(r)
	}
	for _, k := range []string{"scale", "synthetic", "ready", "tenant", "contract", "profile"} {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		delete(m, k)
		reject(m)
	}
	if CheckReadiness(raw, "other", "aws") == nil || CheckReadiness(raw, "fixture-one", "gcp") == nil || CheckReadiness(append(raw, raw...), "fixture-one", "aws") == nil {
		t.Fatal("bad binding")
	}
}
func TestOwnership(t *testing.T) {
	for _, s := range []string{"", "http://localhost", "https://x/admin", "https://user@x", "https://x?", "https://x#"} {
		if ExternalOrigin(s, s) == nil {
			t.Fatal(s)
		}
	}
	const origin = "https://test.invalid"
	if ExternalOrigin(origin, origin) != nil || ExternalOrigin(origin, "https://other.invalid") == nil {
		t.Fatal("allowlist")
	}
	if External().Close() != nil {
		t.Fatal("external cleanup")
	}
	if _, err := StartedHere(nil); err == nil {
		t.Fatal("missing handle")
	}
	sentinel := errors.New("resources remain")
	local, err := StartedHere(func() error { return sentinel })
	if err != nil || !errors.Is(local.Close(), sentinel) {
		t.Fatal("cleanup hidden")
	}
}

func TestAmbiguousReadiness(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/consumer/ready.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{`"ready":false,`, `"READY":false,`, `"\u0072eady":false,`, `"owner":true,`} {
		b := strings.Replace(string(raw), "{", "{"+m, 1)
		if CheckReadiness([]byte(b), "fixture-one", "aws") == nil {
			t.Fatal(m)
		}
	}
	b := strings.Replace(string(raw), `"store":true`, `"store":false,"store":true`, 1)
	if CheckReadiness([]byte(b), "fixture-one", "aws") == nil {
		t.Fatal("store conflict")
	}
}
