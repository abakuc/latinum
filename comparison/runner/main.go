// Command runner compares synthetic inputs on stdin. No listener or credentials.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/comparison/detail"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--account" {
		if detail.Render(os.Stdin, os.Stdout) != nil {
			os.Exit(2)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--seed" {
		var d approval.Directory
		var err error
		if os.Args[2] == "--original" {
			d, err = approval.Original()
		} else {
			var data []byte
			data, err = os.ReadFile(os.Args[2])
			if err == nil {
				d, err = approval.ParseDirectory(data)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if json.NewEncoder(os.Stdout).Encode(d) != nil {
			os.Exit(2)
		}
		return
	}
	var in struct {
		Op        string
		Directory *approval.Directory
		Scope     string
		State     approval.State
		Actor     approval.Actor
		Command   approval.Command
		Now       int64
		Proof     approval.Evidence
	}
	decoder := json.NewDecoder(os.Stdin)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil {
		os.Exit(2)
	}
	ctx := context.Background()
	wasm, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	var engine *approval.Engine
	if in.Directory != nil {
		engine, err = approval.NewWithDirectory(ctx, wasm, *in.Directory)
	} else {
		engine, err = approval.New(ctx, wasm)
	}
	if err != nil {
		panic(err)
	}
	defer engine.Close(ctx)
	var result any
	switch in.Op {
	case "initial":
		result, err = approval.Initial(in.Scope)
	case "preview":
		result, err = engine.Preview(ctx, in.State, in.Actor, in.Command, in.Now)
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
