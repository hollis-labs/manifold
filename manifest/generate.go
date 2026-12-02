package manifest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	gen "github.com/hollis-labs/surface/generate"
)

// Command is the command named in the generated files' headers.
const Command = "manifold generate"

// Options are how Generate runs.
type Options struct {
	// Engine defaults to AppEngine, which uses the app-selected SDK.
	Engine Engine
	// Core is the core set (nil = DefaultCore()).
	Core *CoreSet
	// Dir finds a shared module tree on disk (nil = GoListDir).
	Dir GoModuleDir
	// SkipSubstrate skips `substrate generate` (tests, or a caller that runs it itself).
	SkipSubstrate bool
	// Stdout and Stderr receive `substrate generate`'s output (nil = discarded).
	Stdout, Stderr io.Writer
}

// Result is what Generate wrote from.
type Result struct {
	// File is the manifest read; Root is the repository root (where go.mod is).
	File, Root string
	// App is the app as Surface's generator took it.
	App       gen.App
	Sources   SourceDeclaration
	moduleDir GoModuleDir
	// Warnings are what the developer should know: a deprecated surface.yaml, core modules
	// skipped because they do not exist yet.
	Warnings []string
}

// Describe reads the manifest in file, expands its module set and resolves each module: the
// app as Surface's generator takes it, and the repository root it belongs to.
func Describe(file string, opts Options) (*Result, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	m, warnings, err := Load(file)
	if err != nil {
		return nil, err
	}
	root, modPath, err := goModule(filepath.Dir(file))
	if err != nil {
		return nil, err
	}
	core := DefaultCore()
	if opts.Core != nil {
		core = *opts.Core
	}
	refs, w, err := Expand(m, core)
	warnings = append(warnings, w...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if opts.Dir == nil {
		opts.Dir = CachedGoListDir()
	}
	trees := m.Modules.Sources
	if trees == nil {
		defaults := DefaultSources(root)
		// Old SDKs retain their existing output format and native web source support.
		if len(defaults) > 0 && defaults[0].Catalog != "" {
			trees = defaults
		}
	}
	sources := SourcesFrom(root, modPath, opts.Dir, trees)
	mods, err := Resolve(refs, sources)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	decl, err := declaration(trees, mods, sources)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return &Result{File: file, Root: root, App: m.GenApp(decl.GenModules()), Sources: decl, moduleDir: opts.Dir, Warnings: warnings}, nil
}

// Generate writes the app's generated files from the manifest in file through Surface's
// generator, with the manifest's file name in each header and "manifold generate" as the
// command. Nothing is written when the manifest does not expand or resolve.
func Generate(ctx context.Context, file string, opts Options) (*Result, error) {
	r, err := Describe(file, opts)
	if err != nil {
		return nil, err
	}
	engine := opts.Engine
	if engine == nil {
		engine = AppEngine
	}
	err = engine(ctx, r, gen.Options{
		Source: filepath.Base(r.File), Command: Command,
		SkipSubstrate: opts.SkipSubstrate, Stdout: opts.Stdout, Stderr: opts.Stderr,
	})
	if err != nil {
		return r, fmt.Errorf("%s: %w", r.File, err)
	}
	if err := r.WriteSources(); err != nil {
		return r, err
	}
	return r, nil
}

// GenApp is the manifest as Surface's generator takes it, with the resolved modules.
func (m *Manifest) GenApp(mods []gen.Module) gen.App {
	a := gen.App{
		Name: m.App, Title: m.Title, Addr: m.Addr, Auth: m.Auth, Log: m.Log,
		Modules: mods, Home: m.Home, DevOnly: m.DevOnly,
	}
	if a.Auth == "" {
		a.Auth = DefaultAuth
	}
	if m.Menu != nil {
		menu := &gen.Menu{}
		for _, g := range m.Menu.Groups {
			order := 0
			if g.Order != nil {
				order = *g.Order
			}
			menu.Groups = append(menu.Groups, gen.MenuGroup{ID: g.ID, Title: g.Title, Parent: g.Parent, Order: order})
		}
		for _, it := range m.Menu.Items {
			menu.Items = append(menu.Items, gen.MenuItem{View: it.View, Group: it.Group, Order: it.Order, Hidden: it.Hidden, Title: it.Title})
		}
		for _, p := range m.Menu.Pins {
			menu.Pins = append(menu.Pins, gen.MenuPin{View: p.View, Args: p.Args, Icon: p.Icon, Label: p.Label})
		}
		a.Menu = menu
	}
	return a
}

// goModule is the root of the Go module dir is in (the nearest directory at or above it with a
// go.mod) and its module path.
func goModule(dir string) (root, modPath string, err error) {
	root = dir
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil { //nolint:gosec // walks up from the developer's manifest
			break
		}
		up := filepath.Dir(root)
		if up == root {
			return "", "", errors.New("no go.mod at or above " + dir)
		}
		root = up
	}
	raw, err := os.ReadFile(filepath.Join(root, "go.mod")) //nolint:gosec // the repository's own go.mod
	if err != nil {
		return "", "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if s, ok := strings.CutPrefix(line, "module "); ok {
			return root, strings.Trim(strings.TrimSpace(s), `"`), nil
		}
	}
	return "", "", errors.New("no module line in " + filepath.Join(root, "go.mod"))
}

// FindDefault is the manifest `manifold generate` reads when it is given none, in the
// repository at root: cmd/*/manifold.yaml, else cmd/*/surface.yaml. More than one of the kind
// found is an error that lists them.
func FindDefault(root string) (string, error) {
	for _, name := range []string{FileName, LegacyFileName} {
		found, err := filepath.Glob(filepath.Join(root, "cmd", "*", name))
		if err != nil {
			return "", err
		}
		sort.Strings(found)
		switch len(found) {
		case 0:
			continue
		case 1:
			return found[0], nil
		default:
			rel := make([]string, len(found))
			for i, f := range found {
				rel[i], _ = filepath.Rel(root, f)
			}
			return "", fmt.Errorf("more than one app here (%s): name one with -f", strings.Join(rel, ", "))
		}
	}
	return "", fmt.Errorf("no cmd/*/%s or cmd/*/%s under %s: name the manifest with -f", FileName, LegacyFileName, root)
}
