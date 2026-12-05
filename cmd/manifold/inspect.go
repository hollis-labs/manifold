package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/hollis-labs/manifold/discovery"
)

// runInspect is strictly local and offline; partial reports still exit zero.
// It does not run conformance/generation or infer a live app's behavior.
func runInspect(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("manifold inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("f", "", "app manifest (default cmd/*/manifold.yaml, else surface.yaml)")
	asJSON := fs.Bool("json", false, "print the structured local inspection report")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: manifold inspect [-f MANIFEST] [--json] (offline, read-only)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return 2
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "manifold inspect:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := discovery.Inspect(ctx, wd, *file)
	if err != nil {
		fmt.Fprintln(stderr, "manifold inspect:", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "%s (%s)\nManifest: %s\nLocal inspection: %s (offline; not a conformance result)\n", r.App, r.AppModule, r.Manifest, r.Status)
	for _, scope := range []struct {
		name      string
		contracts []discovery.Contract
	}{{"runtime", r.Runtime}, {"tools", r.Tools}} {
		for _, c := range scope.contracts {
			fmt.Fprintf(stdout, "\n%s %s: declared=%s effective=%s [%s]\n", scope.name, c.Module, c.Declared, c.Effective, c.Status)
			if c.Replacement != "" {
				fmt.Fprintln(stdout, "  replacement:", c.Replacement)
			}
			if c.Source != "" {
				fmt.Fprintln(stdout, "  source:", c.Source)
			}
			for _, doc := range c.Docs {
				fmt.Fprintln(stdout, "  docs:", doc)
			}
		}
	}
	for _, c := range r.Web {
		fmt.Fprintf(stdout, "\nweb %s: declared=%s installed=%s [%s]\n", c.Package, c.Declared, c.Installed, c.Status)
	}
	if r.UIRegistryRef != "" {
		fmt.Fprintln(stdout, "UI registry ref:", r.UIRegistryRef)
	}
	for _, m := range r.Modules {
		fmt.Fprintf(stdout, "\nmodule %s: %s [%s] %s\n", m.ID, m.Ownership, m.Status, m.Import)
	}
	for _, d := range r.Diagnostics {
		fmt.Fprintf(stdout, "\n%s [%s]: %s\n", d.Area, d.Status, d.Message)
		if d.NextAction != "" {
			fmt.Fprintln(stdout, "  next:", d.NextAction)
		}
	}
	return 0
}

// printPrebootHelp adds discovery without maintaining a second list of Surface's
// forwarded commands. Root help continues into the selected SDK's actual CLI help.
func printPrebootHelp(w io.Writer) {
	fmt.Fprint(w, `Manifold commands (before the app starts):
  inspect   local app/contracts/source/docs report; offline, read-only
  connections discover SERVICE_BASE_URL   read a configured service descriptor as JSON
  preview   preview app creation with the existing engine; does not create an app
  generate  write generated app wiring; --install-ui may install registry items
  check     app conformance; default includes scratch generation
  pins      inspect/check platform pins (see pins --help)
  apps      optional fleet inventory; may use network/provider credentials
  drift     optional fleet drift; may use network/provider credentials
Use manifold <command> --help for options.
Forwarded app commands follow. Help needs no running service; live client
commands require the selected app endpoint and, where enabled, authentication.
`)
}
