package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/hollis-labs/manifold/conformance"
	"github.com/hollis-labs/manifold/inventory"
	"github.com/hollis-labs/manifold/manifest"
	"github.com/hollis-labs/manifold/modules/manifold"
)

// `manifold apps`, `manifold drift`, `manifold generate` and `manifold check` run before the
// Surface app starts:
// main.go is generated and Surface's app.Main has no hook for an app's own commands, so they
// are taken here (as hollis-labs/exo takes `exo hub`). Every other argument goes on to the app.
func init() {
	if len(os.Args) < 2 {
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "--help" || os.Args[1] == "-h" || os.Args[1] == "help") {
		printPrebootHelp(os.Stdout)
		return // Surface prints its actual forwarded help, without booting a service.
	}
	if len(os.Args) == 3 && os.Args[1] == "help" {
		switch os.Args[2] {
		case "apps", "drift", "generate", "check", "pins", "inspect", "preview", "connections":
			os.Args = []string{os.Args[0], os.Args[2], "--help"}
		}
	}
	switch os.Args[1] {
	case "apps", "drift", "generate", "check", "pins", "inspect", "preview", "connections":
	default:
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	var code int
	switch os.Args[1] {
	case "connections":
		code = runConnections(ctx, os.Args[2:], os.Stdout, os.Stderr)
	case "inspect":
		code = runInspect(ctx, os.Args[2:], os.Stdout, os.Stderr)
	case "preview":
		code = runPreview(ctx, os.Args[2:], os.Stdout, os.Stderr)
	case "pins":
		code = runPins(ctx, os.Args[2:], os.Stdout, os.Stderr)
	case "generate":
		code = runGenerate(ctx, os.Args[2:], os.Stdout, os.Stderr, manifest.Options{})
	case "check":
		code = runCheck(ctx, os.Args[2:], os.Stdout, os.Stderr, conformance.Options{})
	default:
		code = runCLI(ctx, os.Args[1], os.Args[2:], os.Stdout, os.Stderr, inventory.Build)
	}
	stop()
	os.Exit(code)
}

type buildFunc func(context.Context, inventory.Config) (*inventory.Inventory, error)

func runCLI(ctx context.Context, cmd string, args []string, stdout, stderr io.Writer, build buildFunc) int {
	fs := flag.NewFlagSet("manifold "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	instances := fs.String("instances", "", "instances file (default $MANIFOLD_INSTANCES, else ~/.config/manifold/instances.yaml; - for none)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: manifold %s [--json] [--instances FILE]\n", cmd)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	inv, err := build(ctx, inventory.Config{InstancesFile: *instances, Shape: conformance.InventoryShape(conformance.Options{})})
	if err != nil {
		fmt.Fprintln(stderr, "manifold:", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		var v any = inv
		if cmd == "drift" {
			v = driftReport(inv)
		}
		if err := enc.Encode(v); err != nil {
			fmt.Fprintln(stderr, "manifold:", err)
			return 1
		}
		return 0
	}
	if cmd == "drift" {
		printDrift(stdout, inv)
	} else {
		printApps(stdout, inv)
	}
	for _, e := range manifold.Summarize(inv).Errors {
		fmt.Fprintln(stderr, "warning:", e)
	}
	return 0
}

func lineText(l inventory.Line) string {
	s := "Surface " + dash(l.Surface)
	if l.ProxyLatest != "" && l.ProxyLatest != l.Surface {
		s += " (the Go proxy's @latest still says " + l.ProxyLatest + ")"
	}
	s += " · Substrate " + dash(l.Substrate)
	var npm []string
	for _, p := range inventory.SurfaceNPMPackages {
		if v, ok := l.NPM[p]; ok {
			npm = append(npm, strings.TrimPrefix(p, "@hollis-labs/")+" "+v)
		}
	}
	if len(npm) > 0 {
		s += " · npm " + strings.Join(npm, ", ")
	}
	return s
}

func printApps(w io.Writer, inv *inventory.Inventory) {
	fmt.Fprintf(w, "Line: %s\n%d repositories, %d manifests, %s\n\n", lineText(inv.Line), len(inv.Repos), len(inv.Apps), inv.GeneratedAt.Format(time.RFC3339))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "APP\tREPO\tKIND\tSURFACE GO/NPM/LOCK\tSUBSTRATE\tDRIFT\tSHAPE\tCI\tPRS\tINSTANCES")
	for _, a := range inv.Apps {
		goV, lock := "-", "-"
		if a.Go != nil && a.Go.Surface != "" {
			goV = a.Go.Surface
		}
		if a.Lock != nil && a.Lock.Ref != "" {
			lock = a.Lock.Ref
		}
		drift := a.Drift.Status
		if b := manifold.Behind(a.Drift); b != "" {
			drift += " " + b
		}
		repo := a.Repo
		if a.Archived {
			repo += " (archived)"
		}
		prs := "-"
		if a.OpenPRs != nil {
			prs = fmt.Sprint(*a.OpenPRs)
		}
		var inst []string
		for _, in := range a.Instances {
			s := in.Name + " " + in.Status
			if in.AtHead != nil && !*in.AtHead {
				s += " (not head)"
			}
			inst = append(inst, s)
		}
		shape := "-"
		if a.Shape != nil {
			shape = a.Shape.Status
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s / %s / %s\t%s\t%s\t%s\t%s\t%s\t%s\n", a.ID, repo, a.Kind, goV, dash(manifold.NPMText(a.NPM)), lock,
			substrateText(a.Substrate), drift, shape, manifold.CIText(a.CI), prs, dash(strings.Join(inst, ", ")))
	}
	_ = tw.Flush()
	if len(inv.Unmanaged) > 0 {
		fmt.Fprintf(w, "\nUnmanaged (they look like Manifold apps, and have no manifest):\n")
		for _, u := range inv.Unmanaged {
			fmt.Fprintf(w, "  %s: %s\n", u.Repo, strings.Join(u.Reasons, "; "))
		}
	}
	var none []string
	for _, in := range inv.Instances {
		if in.NoManifest {
			none = append(none, in.Name+" ("+in.Status+")")
		}
	}
	if len(none) > 0 {
		fmt.Fprintf(w, "\nRunning with no manifest: %s\n", strings.Join(none, ", "))
	}
}

func substrateText(s inventory.SubstrateFit) string {
	switch s.Status {
	case "absent":
		return "-"
	case "matches":
		return "line"
	default:
		return s.Status + " " + short(s.App)
	}
}

// short is a pseudo-version's commit, or the version itself.
func short(v string) string {
	if i := strings.LastIndexByte(v, '-'); i >= 0 && len(v)-i-1 == 12 {
		return v[i+1:]
	}
	return v
}

type driftRow struct {
	ID        string                 `json:"id"`
	Key       string                 `json:"key"`
	Kind      string                 `json:"kind"`
	Drift     inventory.Drift        `json:"drift"`
	Substrate inventory.SubstrateFit `json:"substrate"`
}

func driftReport(inv *inventory.Inventory) map[string]any {
	rows := []driftRow{}
	for _, a := range inv.Apps {
		rows = append(rows, driftRow{ID: a.ID, Key: a.Key, Kind: a.Kind, Drift: a.Drift, Substrate: a.Substrate})
	}
	return map[string]any{"generated_at": inv.GeneratedAt, "line": inv.Line, "apps": rows}
}

func printDrift(w io.Writer, inv *inventory.Inventory) {
	fmt.Fprintf(w, "Line: %s\n", lineText(inv.Line))
	for _, a := range inv.Apps {
		head := a.Drift.Status
		if a.Drift.Version != "" {
			head += " at " + a.Drift.Version
		}
		if b := manifold.Behind(a.Drift); b != "" {
			head += ", " + b + " behind"
		}
		fmt.Fprintf(w, "\n%s (%s, %s): %s\n", a.ID, a.Key, a.Kind, head)
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, p := range a.Drift.Pins {
			exact := ""
			if !p.Exact {
				exact = "(not exact)"
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\n", p.Where, p.Version, exact)
		}
		fmt.Fprintf(tw, "  substrate\t%s\t%s\n", dash(a.Substrate.App), a.Substrate.Status)
		_ = tw.Flush()
		for _, n := range a.Drift.Notes {
			fmt.Fprintf(w, "  note: %s\n", n)
		}
	}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
