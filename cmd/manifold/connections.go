package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/hollis-labs/manifold/connections"
)

func runConnections(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("manifold connections", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: manifold connections discover SERVICE_BASE_URL\nRead the public service descriptor and print JSON.")
	}
	discover := len(args) > 0 && args[0] == "discover"
	if discover {
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if !discover || fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	descriptor, err := connections.Discover(ctx, fs.Arg(0))
	if err == nil {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(descriptor)
	}
	if err != nil {
		fmt.Fprintln(stderr, "manifold connections:", err)
		return 1
	}
	return 0
}
