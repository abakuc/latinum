// Command replay stages a synthetic export. It has no ledger client.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/abakuc/latinum/migration"
	"os"
	"os/signal"
)

func main() {
	if len(os.Args) != 6 {
		fmt.Fprintln(os.Stderr, "usage: replay PRIVATE_DIR TENANT SOURCE_HASH FINANCIAL_HASH BUSINESS_HASH_OR_omitted < export.json")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	pins := migration.Pins{Source: os.Args[3], Financial: os.Args[4], Business: os.Args[5]}
	r, err := migration.Replay(ctx, os.Args[1], os.Args[2], pins, os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Replay unconfirmed.", err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		os.Exit(1)
	}
}
