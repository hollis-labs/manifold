package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/hollis-labs/manifold/internal/pins"
	"github.com/hollis-labs/substrate/bom"
)

func runPins(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, "usage: manifold pins <sync|check|substrate-version> [--root DIR]")
		fmt.Fprintln(stdout, "Producer platform pins from the selected Substrate BOM; sync writes files and may fetch the BOM. Not local app inspection.")
		return 0
	}
	if len(args) == 0 || (args[0] != "sync" && args[0] != "check" && args[0] != "substrate-version") {
		fmt.Fprintln(stderr, "usage: manifold pins <sync|check|substrate-version> [--root DIR]")
		return 2
	}
	op := args[0]
	fs := flag.NewFlagSet("manifold pins "+op, flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "Manifold repository root")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "manifold pins: unexpected arguments")
		return 2
	}
	if op == "substrate-version" {
		v, err := pins.Version(*root)
		if err != nil {
			fmt.Fprintln(stderr, "manifold pins:", err)
			return 1
		}
		fmt.Fprintln(stdout, v)
		return 0
	}
	b, v, err := pins.Load(ctx, *root)
	if err != nil {
		fmt.Fprintln(stderr, "manifold pins:", err)
		return 1
	}
	targets := pins.Targets(*root)
	if op == "sync" {
		changed, err := bom.Sync(b, targets)
		if err != nil {
			fmt.Fprintln(stderr, "manifold pins:", err)
			return 1
		}
		for _, p := range changed {
			fmt.Fprintln(stdout, p)
		}
	}
	diffs, err := bom.Check(b, targets)
	if err != nil {
		fmt.Fprintln(stderr, "manifold pins:", err)
		return 1
	}
	for _, d := range diffs {
		fmt.Fprintf(stderr, "%s (run: manifold pins sync)\n", d)
	}
	if len(diffs) != 0 {
		return 1
	}
	fmt.Fprintf(stdout, "Folio and CI pins match Substrate %s\n", v)
	return 0
}
