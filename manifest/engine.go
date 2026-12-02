package manifest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	gen "github.com/hollis-labs/surface/generate"
	"gopkg.in/yaml.v3"
)

// Engine writes the already resolved app. The default runs the app-selected Surface engine.
// LinkedEngine is available to callers deliberately testing against the CLI build's engine.
type Engine func(context.Context, *Result, gen.Options) error

// LinkedEngine deliberately uses the generator linked into the CLI, for fixture tests.
func LinkedEngine(ctx context.Context, r *Result, opts gen.Options) error {
	return gen.Generate(ctx, r.Root, filepath.Dir(r.File), r.App, opts)
}

// AppEngine compiles the adapter against the SDK selected by the app's Go graph, from the
// app root. The adapter has no go.mod, and never adds the Manifold CLI to the app graph.
func AppEngine(ctx context.Context, r *Result, opts gen.Options) error {
	find := r.moduleDir
	if find == nil {
		find = CachedGoListDir()
	}
	dir, err := find(r.Root, "github.com/hollis-labs/surface")
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "generate")); errors.Is(err, os.ErrNotExist) {
		return legacyEngine(ctx, r, opts)
	} else if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "manifold-engine-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	raw, err := json.Marshal(struct {
		Root, Dir       string
		App             gen.App
		Source, Command string
		SkipSubstrate   bool
	}{
		r.Root, filepath.Dir(r.File), r.App, opts.Source, opts.Command, opts.SkipSubstrate,
	})
	if err != nil {
		return err
	}
	input := filepath.Join(tmp, "input.json")
	if err := os.WriteFile(input, raw, 0o600); err != nil {
		return err
	}
	helper := filepath.Join(tmp, "main.go")
	if err := os.WriteFile(helper, []byte(engineAdapter), 0o600); err != nil {
		return err
	}
	return runEngine(ctx, r.Root, opts, "run", helper, input)
}

// This small protocol adapter is compiled by the app, not linked into the tool's SDK graph.
const engineAdapter = `package main
import (
 "context"
 "encoding/json"
 "fmt"
 "os"
 gen "github.com/hollis-labs/surface/generate"
)
func main() {
 var in struct {Root,Dir string; App gen.App; Source,Command string; SkipSubstrate bool}
 raw,err := os.ReadFile(os.Args[1])
 if err == nil {err = json.Unmarshal(raw,&in)}
 if err == nil {err = gen.Generate(context.Background(),in.Root,in.Dir,in.App,gen.Options{Source:in.Source,Command:in.Command,SkipSubstrate:in.SkipSubstrate,Stdout:os.Stdout,Stderr:os.Stderr})}
 if err != nil {fmt.Fprintln(os.Stderr,err);os.Exit(1)}
}
`

func runEngine(ctx context.Context, root string, opts gen.Options, args ...string) error {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir, cmd.Stdout = root, opts.Stdout
	cmd.Env = appGoEnv()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("app-selected Surface generator: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if opts.Stderr != nil {
		_, _ = opts.Stderr.Write([]byte(stderr.String()))
	}
	return nil
}

// Releases before the generate package only expose the CLI and do not support app metadata
// or arbitrary bare web specifiers. Refuse those requests instead of silently losing them.
func legacyEngine(ctx context.Context, r *Result, opts gen.Options) error {
	if r.App.Home != "" || r.App.Menu != nil || len(r.App.DevOnly) > 0 {
		return fmt.Errorf("app-selected Surface generator predates home/menu/dev_only support")
	}
	if opts.SkipSubstrate {
		return fmt.Errorf("app-selected legacy Surface generator cannot skip Substrate generation")
	}
	for _, m := range r.App.Modules {
		if strings.HasPrefix(m.Web, "@") && !strings.HasPrefix(m.Web, "@surface/modules/") {
			return fmt.Errorf("app-selected legacy Surface generator cannot resolve web specifier %q; use an explicit relative web entry", m.Web)
		}
	}
	input := legacy{App: r.App.Name, Title: r.App.Title, Addr: r.App.Addr, Auth: r.App.Auth, Log: r.App.Log, Modules: r.Sources.Modules}
	raw, err := yaml.Marshal(input)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(r.File), ".manifold-surface-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := runEngine(ctx, r.Root, opts, "run", "github.com/hollis-labs/surface/cmd/surface", "generate", "-f", f.Name()); err != nil {
		return err
	}
	// The old CLI hardcodes surface.yaml in its headers. Preserve provenance without
	// changing the selected SDK's templates or introducing metadata its page cannot read.
	for _, name := range []string{
		filepath.Join(filepath.Dir(r.File), "substrate.yaml"),
		filepath.Join(filepath.Dir(r.File), "surface_wiring.go"),
		filepath.Join(filepath.Dir(r.File), "main.go"),
		filepath.Join(filepath.Dir(r.File), "webui", "embed.go"),
		filepath.Join(r.Root, "web", "src", "generated", r.App.Name+".ts"),
	} {
		raw, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		lines := strings.Split(string(raw), "\n")
		for i, line := range lines {
			if !strings.HasPrefix(line, "//") && !strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.ReplaceAll(line, "from surface.yaml", "from "+opts.Source)
			line = strings.ReplaceAll(line, "the modules surface.yaml lists", "the modules "+opts.Source+" lists")
			lines[i] = strings.ReplaceAll(line, "`surface generate`", "`"+opts.Command+"`")
		}
		if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			return err
		}
	}
	return nil
}
