package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/hollis-labs/manifold/manifest"
)

// runGenerate is `manifold generate [-f path]`: it reads the app's manifest (by default the one
// cmd/*/manifold.yaml in the current directory, else the one cmd/*/surface.yaml), expands and
// resolves its modules and writes the app's generated files through Surface's generator.
func runGenerate(ctx context.Context, args []string, stdout, stderr io.Writer, opts manifest.Options) int {
	fs := flag.NewFlagSet("manifold generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	installUI := fs.Bool("install-ui", false, "install selected module and app page registry requirements after generation")
	file := fs.String("f", "", "the app's manifold.yaml (default: cmd/*/manifold.yaml, else cmd/*/surface.yaml)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: manifold generate [-f cmd/<app>/manifold.yaml]")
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
	path := *file
	if path == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(stderr, "manifold generate:", err)
			return 1
		}
		if path, err = manifest.FindDefault(wd); err != nil {
			fmt.Fprintln(stderr, "manifold generate:", err)
			return 1
		}
	}
	if opts.Stdout == nil {
		opts.Stdout = stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = stderr
	}
	r, err := manifest.Generate(ctx, path, opts)
	if r != nil {
		for _, w := range r.Warnings {
			fmt.Fprintln(stderr, "warning:", w)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "manifold generate:", err)
		return 1
	}
	if *installUI {
		items, err := r.Sources.RequiredRegistryItems(r.Root)
		if err == nil && len(items) > 0 {
			args := append([]string{"--no-install", "surface-ui", "add"}, items...)
			cmd := exec.CommandContext(ctx, "npx", args...)
			cmd.Dir, cmd.Stdout, cmd.Stderr = r.Root, stdout, stderr
			err = cmd.Run()
		}
		if err != nil {
			fmt.Fprintln(stderr, "manifold generate: install UI:", err)
			return 1
		}
	}
	ids := make([]string, len(r.App.Modules))
	for i, m := range r.App.Modules {
		ids[i] = m.ID
	}
	fmt.Fprintf(stdout, "generated %s from %s: %d modules %v\n", r.App.Name, path, len(ids), ids)
	return 0
}
