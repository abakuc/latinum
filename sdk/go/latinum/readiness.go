// Package latinum contains client-side checks for the synthetic consumer contract.
// These checks neither authorise an operation nor establish server identity.
package latinum

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"unicode/utf8"
)

var ErrUnavailable = errors.New("incompatible or unavailable synthetic installation")

type Readiness struct {
	Contract     string          `json:"contract"`
	Tenant       string          `json:"tenant"`
	Profile      string          `json:"profile"`
	Scale        int             `json:"scale"`
	Synthetic    bool            `json:"synthetic"`
	Ready        bool            `json:"ready"`
	Dependencies map[string]bool `json:"dependencies"`
	Capabilities []string        `json:"capabilities"`
}

// CheckReadiness checks a response from an already authenticated origin.
// Inputs must be supplied independently of the response.
func CheckReadiness(body []byte, tenant, profile string) error {
	if len(body) > 16384 || strings.TrimSpace(tenant) == "" || (profile != "aws" && profile != "cloudflare" && profile != "gcp" && profile != "postgres") {
		return ErrUnavailable
	}
	if !utf8.Valid(body) || !json.Valid(body) || !exactObject(body, "contract", "scale", "tenant", "profile", "synthetic", "ready", "dependencies", "capabilities") {
		return ErrUnavailable
	}
	var r Readiness
	if json.Unmarshal(body, &r) != nil || r.Contract != "latinum.synthetic.v1" || r.Tenant != tenant || r.Profile != profile || r.Scale != 7 || !r.Synthetic || !r.Ready {
		return ErrUnavailable
	}
	for _, key := range []string{"ledger", "broker", "store", "identity", "policy"} {
		if !r.Dependencies[key] {
			return ErrUnavailable
		}
	}
	required := map[string]bool{"register": true, "transfer": true, "reserve": true, "post": true, "partial": true, "void": true, "reconcile": true}
	for _, name := range r.Capabilities {
		delete(required, name)
	}
	if len(required) != 0 {
		return ErrUnavailable
	}
	return nil
}

// ExternalOrigin never grants local ownership, even for localhost.
func ExternalOrigin(endpoint, allowed string) error {
	u, err := url.Parse(endpoint)
	if err != nil || endpoint != allowed || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || strings.ContainsAny(endpoint, "?#") {
		return ErrUnavailable
	}
	return nil
}

// Installation records launch provenance outside any server response.
// Ownership exists only when a launcher returned a local, scoped teardown.
type Installation struct{ stop func() error }

func External() Installation { return Installation{} }
func StartedHere(cleanup func() error) (Installation, error) {
	if cleanup == nil {
		return Installation{}, ErrUnavailable
	}
	return Installation{stop: sync.OnceValue(cleanup)}, nil
}
func (i Installation) Close() error {
	if i.stop == nil {
		return nil
	}
	return i.stop()
}

// exactObject checks decoded member names before encoding/json can fold case
// or silently replace an earlier refusal with a later value.
func exactObject(body []byte, fields ...string) bool {
	allowed := map[string]bool{}
	for _, field := range fields {
		allowed[field] = true
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return false
	}
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok || !allowed[name] {
			return false
		}
		delete(allowed, name)
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return false
		}
		if name == "dependencies" && !exactObject(raw, "ledger", "broker", "store", "identity", "policy") {
			return false
		}
	}
	return len(allowed) == 0
}
