package migration

import (
	"context"
	"reflect"
	"testing"
)

func fixture() (Snapshot, Financial, Projection) {
	s := Snapshot{"alpha", 7, 3, []Account{{"left", "XAU"}, {"right", "XAU"}}, []Event{
		{1, "a", "transfer", "left", "right", "XAU", "9007199254740993", "", true},
		{2, "b", "reserve", "left", "right", "XAU", "13", "", false},
		{3, "c", "reserve", "right", "left", "XAU", "2", "", false},
	}}
	f := Financial{"1.0", map[string]string{"left": "l", "right": "r"}}
	p := Projection{"alpha", []Position{
		{"left", "l", "XAU", Totals{"9007199254740993", "0", "13", "2"}},
		{"right", "r", "XAU", Totals{"0", "9007199254740993", "2", "13"}},
	}, []Event{
		{1, "a", "transfer", "l", "r", "XAU", "9007199254740993", "", true},
		{2, "b", "reserve", "l", "r", "XAU", "13", "", false},
		{3, "c", "reserve", "r", "l", "XAU", "2", "", false},
	}}
	return s, f, p
}
func TestSeparate(t *testing.T) {
	s, f, p := fixture()
	ctx := context.Background()
	bare := Compare(ctx, Pin(s, f, nil), s, f, nil, &p, nil)
	if bare.Financial != "matched" || bare.Business != "omitted" {
		t.Fatal(bare)
	}
	b := &Business{"v1", map[string]string{"x": "one", "y": "two"}, map[string]string{"left": "x"}, []Edge{{"x", "y"}}}
	pins := Pin(s, f, b)
	for i := 0; i < 2; i++ {
		r := Compare(ctx, Pin(s, f, b), s, f, b, &p, b)
		if r.Business != "matched" || r.Financial != "matched" || !reflect.DeepEqual(r.Projection, bare.Projection) || !reflect.DeepEqual(r.Unmapped, []string{"right"}) {
			t.Fatal(r)
		}
		b.Labels["x"] = "changed"
		b.Edges[0] = Edge{"y", "x"}
	}
	if Compare(ctx, pins, s, f, b, &p, b).Business != "blocked" {
		t.Fatal("stale")
	}
	b.Edges[0].To = "missing"
	if r := Compare(ctx, Pin(s, f, b), s, f, b, &p, b); r.Business != "blocked" || r.Financial != "matched" {
		t.Fatal(r)
	}
	if Compare(ctx, pins, s, f, nil, &p, nil).Business != "blocked" {
		t.Fatal("silently dropped")
	}
	if Compare(ctx, pins, s, f, b, nil, nil).Financial != "unknown" {
		t.Fatal("missing observation")
	}
}
func TestQuarantine(t *testing.T) {
	for i, change := range []func(*Snapshot){
		func(s *Snapshot) { s.Events[0].Kind = "opening" },
		func(s *Snapshot) { s.Events[1].Amount = "0.0001" },
		func(s *Snapshot) { s.Events[1].ID = "a" },
		func(s *Snapshot) { s.Events[1].Asset = "EUR" },
		func(s *Snapshot) { s.Events[1].Sequence = 3 },
		func(s *Snapshot) { s.Events = s.Events[:2] },
		func(s *Snapshot) { s.Events[2].Linked = true },
		func(s *Snapshot) { s.Events[2].Kind = "void"; s.Events[2].PendingID = "b" },
		func(s *Snapshot) { s.Scale = 2 },
	} {
		s, f, p := fixture()
		change(&s)
		if got := Compare(context.Background(), Pin(s, f, nil), s, f, nil, &p, nil); got.Financial != "blocked" || len(got.Projection.Events) != 0 {
			t.Fatal(i, got)
		}
	}
}
func TestReplay(t *testing.T) {
	s, f, p := fixture()
	pins := Pin(s, f, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := Compare(ctx, pins, s, f, nil, &p, nil); r.Financial != "unknown" || len(r.Projection.Events) != 0 {
		t.Fatal(r)
	}
	for i := 0; i < 2; i++ {
		if Compare(context.Background(), pins, s, f, nil, &p, nil).Financial != "matched" {
			t.Fatal(i)
		}
	}
	p.Positions[0].Totals.DebitsPending = "0"
	if Compare(context.Background(), pins, s, f, nil, &p, nil).Financial != "mismatch" {
		t.Fatal("pending")
	}
	p.Events = p.Events[:2]
	if Compare(context.Background(), pins, s, f, nil, &p, nil).Financial != "mismatch" {
		t.Fatal("missing event")
	}
	s.Events = append(s.Events, Event{4, "d", "post", "left", "right", "XAU", "13", "b", false}, Event{5, "e", "void", "right", "left", "XAU", "2", "c", false})
	s.Count = 5
	if Compare(context.Background(), pins, s, f, nil, &p, nil).Financial != "blocked" {
		t.Fatal("stale snapshot")
	}
	r := Compare(context.Background(), Pin(s, f, nil), s, f, nil, nil, nil)
	if r.Financial != "unknown" || r.Projection.Positions[0].Totals != (Totals{"9007199254741006", "0", "0", "0"}) {
		t.Fatal(r)
	}
}
