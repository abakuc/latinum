// Command formance normalises the synthetic fixture profile for offline inspection.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strconv"

	"github.com/abakuc/latinum/migration"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "usage: formance PRIVATE_DIR TENANT RAW_SHA256 POSTING_COUNT < fixture.json")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	n, err := strconv.Atoi(os.Args[4])
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid expected count")
		os.Exit(2)
	}
	input, err := migration.NormalizeFormance(ctx, os.Args[1], os.Args[2], os.Args[3], n, os.Stdin)
	if err != nil || json.NewEncoder(os.Stdout).Encode(input) != nil {
		fmt.Fprintln(os.Stderr, "normalisation unconfirmed")
		os.Exit(1)
	}
}
