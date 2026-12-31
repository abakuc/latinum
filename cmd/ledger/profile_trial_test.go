package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
)

// Trial only: warm loads, as one payment sees them in the packaged host.
func BenchmarkWarmLoad(b *testing.B) {
	for _, n := range []int{100, 500, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			m, _, _ := written(rand.New(rand.NewPCG(1, 2)), n)
			c := &prefixStore{store: m}
			c.clear()
			j := journal{"alpha", c}
			if _, err := j.load(context.Background()); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := j.load(context.Background()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
func BenchmarkValidOnly(b *testing.B) {
	for _, n := range []int{100, 500, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			m, _, _ := written(rand.New(rand.NewPCG(1, 2)), n)
			rows, err := journal{"alpha", m}.load(context.Background())
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				for i, r := range rows {
					if !valid(rows[:i], r.entry) {
						b.Fatal(i)
					}
				}
			}
		})
	}
}
