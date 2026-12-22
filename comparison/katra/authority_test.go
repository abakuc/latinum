// Package comparison exercises the pinned public Katra adapter with Latinum's
// actual Cedar policy. There are no sessions, credentials or ledger writes here.
package comparison

import (
	"context"
	"os"
	"testing"

	"github.com/abakuc/katra"
	"github.com/abakuc/latinum/conformance/authority"
	cedar "github.com/cedar-policy/cedar-go"
)

func uid(kind, id string) cedar.EntityUID {
	return cedar.NewEntityUID(cedar.EntityType("Latinum::"+kind), cedar.String(id))
}

// A permit under the required conditions is only a candidate. The Katra
// decision must still verify those conditions and consume the proof.
func candidate(ps *cedar.PolicySet, grants map[katra.Binding]string) katra.Policy {
	return func(_ context.Context, b katra.Binding, r katra.Request) (katra.Decision, error) {
		role := grants[b]
		if role == "" || r.ResourceType != "instruction" || r.ResourceID != "payment-1" || r.Revision != "policy-1" || r.Operation != "terms-1" || r.Audience != "ledger" || r.Tenant != "tenant-1" {
			return "", nil
		}
		actor, inst := uid("Actor", b.Subject), uid("Instruction", r.ResourceID)
		entities := cedar.EntityMap{
			actor: {UID: actor, Attributes: cedar.NewRecord(cedar.RecordMap{
				"tenant": cedar.String(b.Tenant), "ledger": cedar.String("scope-1"), "human": cedar.Boolean(b.Kind == "human"),
				"maker": cedar.Boolean(role == "operations"), "checker": cedar.Boolean(role == "reviewer"),
			})},
			inst: {UID: inst, Attributes: cedar.NewRecord(cedar.RecordMap{
				"tenant": cedar.String(r.Tenant), "ledger": cedar.String("scope-1"), "author": uid("Actor", "author"),
			})},
		}
		review := r.Action == "approve" || r.Action == "reject"
		result, diag := cedar.Authorize(ps, entities, cedar.Request{
			Principal: actor, Action: uid("Action", r.Action), Resource: inst,
			Context: cedar.NewRecord(cedar.RecordMap{"current": cedar.True, "steppedUp": cedar.Boolean(review)}),
		})
		if result != cedar.Allow || len(diag.Errors) != 0 {
			return "", nil
		}
		if review {
			return katra.StepUp, nil
		}
		return katra.Allow, nil
	}
}

func facts(subject, kind, action string) katra.Facts {
	b := katra.Binding{Issuer: "https://issuer.example", Subject: subject, Kind: kind, Audience: "ledger", Tenant: "tenant-1"}
	r := katra.Request{Tenant: b.Tenant, Audience: b.Audience, ResourceType: "instruction", ResourceID: "payment-1", Action: action, Revision: "policy-1", Operation: "terms-1"}
	return katra.Facts{Expected: b, Assertion: katra.Assertion{Binding: b, Session: "session", Generation: 1, Verified: true, Issued: 100, Expires: 500},
		State: katra.State{Binding: b, Active: true, Generation: 1}, Now: 200, Request: r, MaxAge: 50,
		Proof: &katra.Proof{Binding: b, Session: "session", Generation: 1, Request: r, ID: "review-1", At: 195, Verified: true}}
}

func TestAuthority(t *testing.T) {
	ctx := t.Context()
	buf, err := os.ReadFile(os.Getenv("KATRA_WASM"))
	if err != nil {
		t.Fatal("run make verify", err)
	}
	engine, err := katra.New(ctx, buf)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close(ctx)
	ps, err := cedar.NewPolicySetFromBytes("transfer.cedar", []byte(authority.Transfer()))
	if err != nil {
		t.Fatal(err)
	}
	proposal := facts("author", "workload", "propose")
	proposal.Proof = nil
	reviewer := facts("reviewer", "human", "approve")
	self := facts("author", "human", "approve")
	robot := facts("robot", "workload", "approve")
	roles := map[katra.Binding]string{proposal.Expected: "operations", reviewer.Expected: "reviewer", self.Expected: "reviewer", robot.Expected: "reviewer"}
	policy := candidate(ps, roles)
	used := false
	consume := func(_ context.Context, id string) (bool, error) {
		if used || id != "review-1" {
			return false, nil
		}
		used = true
		return true, nil
	}
	check := func(label string, f katra.Facts, allow bool) {
		t.Helper()
		if got := engine.Authorize(ctx, f, policy, consume) == nil; got != allow {
			t.Fatalf("%s got %v", label, got)
		}
	}
	check("workload proposal", proposal, true)
	check("no membership", facts("guest", "human", "approve"), false)
	check("workload review", robot, false)
	check("self approval", self, false)
	for name, change := range map[string]func(*katra.Facts){
		"wrong audience":       func(f *katra.Facts) { f.Assertion.Binding.Audience = "service" },
		"other tenant":         func(f *katra.Facts) { f.Assertion.Binding.Tenant = "tenant-2" },
		"revocation":           func(f *katra.Facts) { f.State.Active = false },
		"expiry":               func(f *katra.Facts) { f.Now = f.Assertion.Expires },
		"changed policy":       func(f *katra.Facts) { f.Request.Revision = "policy-2" },
		"changed terms":        func(f *katra.Facts) { f.Proof.Request.Operation = "terms-0" },
		"missing confirmation": func(f *katra.Facts) { f.Proof = nil },
	} {
		f := facts("reviewer", "human", "approve")
		change(&f)
		check(name, f, false)
	}
	if used {
		t.Fatal("consumed on denial")
	}
	check("human reviewer", reviewer, true)
	check("repeated confirmation", reviewer, false)
}
