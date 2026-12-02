package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/hollis-labs/manifold/conformance"
)

// runCheck is `manifold check [-f manifest] [--json]`: the app's conformance. It exits 1 when
// a check fails (an error; warnings pass), 2 on bad usage.
func runCheck(ctx context.Context, args []string, stdout, stderr io.Writer, opts conformance.Options) int {
	fs := flag.NewFlagSet("manifold check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("f", "", "the app's manifest (default: cmd/*/manifold.yaml, else cmd/*/surface.yaml)")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	noGen := fs.Bool("no-generate", false, "skip generated.current (it generates into a scratch copy, which needs the Go toolchain)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: manifold check [-f cmd/<app>/manifold.yaml] [--json] [--no-generate]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "manifold check:", err)
		return 1
	}
	if *noGen {
		opts.Generate, opts.Dir = false, wd
		opts.NotRunWhy = "skipped (--no-generate)"
	}
	rep := conformance.CheckDir(ctx, wd, *file, opts)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintln(stderr, "manifold check:", err)
			return 1
		}
	} else {
		fmt.Fprint(stdout, rep.Text())
	}
	if rep.Status == conformance.Error {
		return 1
	}
	return 0
}
