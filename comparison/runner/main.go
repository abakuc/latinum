// Command runner compares synthetic inputs on stdin. No listener or credentials.
package main

import (
	"context"
	"encoding/json"
	"os"

	"github.com/abakuc/latinum/approval"
)

func main() {
	var in struct {
		Op      string
		Scope   string
		State   approval.State
		Actor   approval.Actor
		Command approval.Command
		Now     int64
		Proof   approval.Evidence
	}
	if json.NewDecoder(os.Stdin).Decode(&in) != nil {
		os.Exit(2)
	}
	ctx := context.Background()
	wasm, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	engine, err := approval.New(ctx, wasm)
	if err != nil {
		panic(err)
	}
	defer engine.Close(ctx)
	var result any
	switch in.Op {
	case "initial":
		result, err = approval.Initial(in.Scope)
	case "view":
		result, err = engine.View(ctx, in.State, in.Actor, in.Now)
	case "change":
		result, err = engine.Transition(ctx, in.State, in.Actor, in.Command, in.Now, in.Proof)
	default:
		os.Exit(2)
	}
	if err != nil {
		os.Exit(3)
	}
	if json.NewEncoder(os.Stdout).Encode(result) != nil {
		os.Exit(2)
	}
}
