package manifest

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	gen "github.com/hollis-labs/surface/generate"
)

// Source is a place a module id can come from.
type Source interface {
	// Name says which source this is, in errors ("the app's modules/").
	Name() string
	// Lookup resolves id: the Go import path and the page entry ("" for none). ok is false
	// when the source has no module id.
	Lookup(id string) (m gen.Module, ok bool, err error)
}

// AppModules is the app's own module tree: <Root>/modules/<id>, imported as
// <ModulePath>/modules/<id>, with the page entry modules/<id>/web/index.tsx when it exists.
type AppModules struct {
	Root, ModulePath string
}

// Name implements Source.
func (s AppModules) Name() string { return "the app's modules/" }

// Lookup implements Source.
func (s AppModules) Lookup(id string) (gen.Module, bool, error) {
	dir := filepath.Join(s.Root, "modules", id)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() { //nolint:gosec // a module directory of the developer's repository; the id is checked
		return gen.Module{}, false, nil
	}
	m := gen.Module{ID: id, Import: s.ModulePath + "/modules/" + id}
	if _, err := os.Stat(filepath.Join(dir, "web", "index.tsx")); err == nil { //nolint:gosec // same module directory
		m.Web = "modules/" + id + "/web/index.tsx"
	}
	return m, true, nil
}

// SharedTree is a Go module whose modules/<id> packages any app may use: the import path is
// <Module>/modules/<id>, and the page entry is <WebPrefix><id> when the module on disk has
// modules/<id>/web/index.tsx. The page resolves that specifier itself (Surface's surfacePage()
// Vite plugin resolves "@surface/modules/<id>"), so the generated file names no path on disk.
type SharedTree struct {
	// Module is the Go module path.
	Module string
	// WebPrefix is the page specifier prefix of its modules' views.
	WebPrefix string
}

// SharedModules are the module trees a plain id falls back to after the app's own modules/,
// in the order they are tried. Today they are Surface's modules; phase 1 of the move replaces
// them with Manifold's, here and nowhere else.
var SharedModules = []SharedTree{
	{Module: "github.com/hollis-labs/surface", WebPrefix: "@surface/modules/"},
}

// GoModuleDir is where the Go module path is on disk as the Go module at root requires it.
type GoModuleDir func(root, module string) (string, error)

// SharedSource is a SharedTree as a Source for the app whose Go module is at Root.
type SharedSource struct {
	Tree SharedTree
	Root string
	// Dir finds the module on disk (default GoListDir).
	Dir GoModuleDir

	once sync.Once
	dir  string
	err  error
}

// Name implements Source.
func (s *SharedSource) Name() string { return s.Tree.Module + "/modules" }

// Lookup implements Source. A module the tree does not have is not found here, so the error
// names every source instead of a generated import that does not build.
func (s *SharedSource) Lookup(id string) (gen.Module, bool, error) {
	s.once.Do(func() {
		find := s.Dir
		if find == nil {
			find = GoListDir
		}
		s.dir, s.err = find(s.Root, s.Tree.Module)
	})
	if s.err != nil {
		return gen.Module{}, false, s.err
	}
	dir := filepath.Join(s.dir, "modules", id)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() { //nolint:gosec // a module directory in the Go module cache; the id is checked
		return gen.Module{}, false, nil
	}
	m := gen.Module{ID: id, Import: s.Tree.Module + "/modules/" + id}
	if _, err := os.Stat(filepath.Join(dir, "web", "index.tsx")); err == nil { //nolint:gosec // same module directory
		m.Web = s.Tree.WebPrefix + id
	}
	return m, true, nil
}

// Sources is the ordered source list for the app whose Go module (path modulePath) is at
// root: the app's own modules/, then each of SharedModules except the app's own module (whose
// modules/ is the app's). dir finds a shared module on disk (nil = GoListDir).
func Sources(root, modulePath string, dir GoModuleDir) []Source {
	out := []Source{AppModules{Root: root, ModulePath: modulePath}}
	for _, t := range SharedModules {
		if t.Module == modulePath {
			continue
		}
		out = append(out, &SharedSource{Tree: t, Root: root, Dir: dir})
	}
	return out
}

// Resolve resolves each module from the first source that has it. An added module's own
// import or web wins over what a source says; a module that names its import needs no source.
func Resolve(refs []ModuleRef, sources []Source) ([]gen.Module, error) {
	out := make([]gen.Module, 0, len(refs))
	var errs []error
	for _, r := range refs {
		m, err := resolveOne(r, sources)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, m)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

func resolveOne(r ModuleRef, sources []Source) (gen.Module, error) {
	if r.Import != "" {
		return gen.Module{ID: r.ID, Import: r.Import, Web: r.Web}, nil
	}
	names := make([]string, 0, len(sources))
	for _, s := range sources {
		m, ok, err := s.Lookup(r.ID)
		if err != nil {
			return gen.Module{}, fmt.Errorf("module %s: %s: %w", r.ID, s.Name(), err)
		}
		if ok {
			if r.Web != "" {
				m.Web = r.Web
			}
			return m, nil
		}
		names = append(names, s.Name())
	}
	return gen.Module{}, fmt.Errorf("module %s: not found in %s; name its import in add if it lives elsewhere", r.ID, strings.Join(names, " or "))
}

// GoListDir is where module is on disk as `go list -m` reports it from root (the Go module
// cache, or a replace target), downloading it first when it is required but not downloaded
// yet (a fresh CI checkout). It is what Surface's cmd/surface does.
func GoListDir(root, module string) (string, error) {
	list := func() (string, error) {
		c := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module) //nolint:gosec // fixed arguments
		c.Dir = root
		var stderr strings.Builder
		c.Stderr = &stderr
		out, err := c.Output()
		if err != nil {
			return "", fmt.Errorf("find %s from %s (is it in go.mod?): %w: %s", module, root, err, strings.TrimSpace(stderr.String()))
		}
		return strings.TrimSpace(string(out)), nil
	}
	d, err := list()
	if err != nil {
		return "", err
	}
	if d == "" {
		c := exec.Command("go", "mod", "download", module) //nolint:gosec // fixed arguments
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			return "", fmt.Errorf("go mod download %s: %w: %s", module, err, strings.TrimSpace(string(out)))
		}
		if d, err = list(); err != nil {
			return "", err
		}
		if d == "" {
			return "", fmt.Errorf("go list -m %s: no directory after go mod download", module)
		}
	}
	return d, nil
}
