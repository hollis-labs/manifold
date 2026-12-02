package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/hollis-labs/manifold/internal/modulecatalog"
	gen "github.com/hollis-labs/surface/generate"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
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
	if _, err := CollectionModuleDir(s.Root, id, m.Web); err != nil {
		return gen.Module{}, false, err
	}
	return m, true, nil
}

// SharedTree is a Go module whose modules/<id> packages any app may use: the import path is
// <Module>/modules/<id>, and the page entry is <WebPrefix><id> when the module on disk has
// modules/<id>/web/index.tsx. The generated source declaration supplies the selected entries
// to surfacePage's moduleSources API without committing paths on disk.
type SharedTree struct {
	// Module is the Go module path.
	Module string `yaml:"module" json:"module"`
	// WebPrefix is the page specifier prefix of its modules' views.
	WebPrefix string `yaml:"web_prefix" json:"webPrefix"`
	// Catalog is a relative collection catalog path; empty retains tree discovery.
	Catalog string `yaml:"catalog,omitempty" json:"catalog,omitempty"`
}

// Collection is the published reusable-module source. Its version belongs to the app's go.mod.
var Collection = SharedTree{Module: "github.com/hollis-labs/manifold-modules", WebPrefix: "@manifold/modules/", Catalog: "collection.json"}

// SharedModules are the default sources for new apps.
var SharedModules = []SharedTree{Collection}

// DefaultSources retains implicit Surface discovery for pre-extraction apps. An explicit
// sources declaration always wins. Modern apps must require the collection; a missing
// collection is an error, never a fallback to the CLI's embedded catalog or SDK modules.
func DefaultSources(root string) []SharedTree {
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err == nil {
		f, err := modfile.ParseLax("go.mod", raw, nil)
		if err == nil {
			legacy := false
			for _, r := range f.Require {
				if r.Mod.Path == Collection.Module {
					return SharedModules
				}
				if r.Mod.Path == "github.com/hollis-labs/surface" && semver.Compare(r.Mod.Version, "v0.29.0") < 0 {
					legacy = true
				}
			}
			if legacy {
				return []SharedTree{{Module: "github.com/hollis-labs/surface", WebPrefix: "@surface/modules/"}}
			}
		}
	}
	return SharedModules
}

// GoModuleDir is where the Go module path is on disk as the Go module at root requires it.
type GoModuleDir func(root, module string) (string, error)

// SharedSource is a SharedTree as a Source for the app whose Go module is at Root.
type SharedSource struct {
	Tree SharedTree
	Root string
	// Dir finds the module on disk (default GoListDir).
	Dir GoModuleDir

	once    sync.Once
	dir     string
	err     error
	catalog *modulecatalog.ModulesFile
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
		if s.err == nil && s.Tree.Catalog != "" {
			s.catalog, s.err = LoadCollection(s.dir, s.Tree)
		}
	})
	if s.err != nil {
		return gen.Module{}, false, s.err
	}
	if s.catalog != nil {
		for _, entry := range s.catalog.Modules {
			if entry.ID == id {
				if _, err := CollectionModuleDir(s.dir, id, entry.Web); err != nil {
					return gen.Module{}, false, err
				}
				m := gen.Module{ID: id, Import: entry.Package}
				if entry.Web != "" {
					m.Web = s.Tree.WebPrefix + id
				}
				return m, true, nil
			}
		}
		return gen.Module{}, false, nil
	}
	dir := filepath.Join(s.dir, "modules", id)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() { //nolint:gosec // a module directory in the Go module cache; the id is checked
		return gen.Module{}, false, nil
	}
	m := gen.Module{ID: id, Import: s.Tree.Module + "/modules/" + id}
	if _, err := os.Stat(filepath.Join(dir, "web", "index.tsx")); err == nil { //nolint:gosec // same module directory
		m.Web = s.Tree.WebPrefix + id
	}
	web := ""
	if m.Web != "" {
		web = "modules/" + id + "/web/index.tsx"
	}
	if _, err := CollectionModuleDir(s.dir, id, web); err != nil {
		return gen.Module{}, false, err
	}
	return m, true, nil
}

// Sources is the ordered source list for the app whose Go module (path modulePath) is at
// root: the app's own modules/, then each of SharedModules except the app's own module (whose
// modules/ is the app's). dir finds a shared module on disk (nil = GoListDir).
func Sources(root, modulePath string, dir GoModuleDir) []Source {
	return SourcesFrom(root, modulePath, dir, nil)
}

// SourcesFrom uses explicitly selected trees, or the legacy defaults when trees is nil.
func SourcesFrom(root, modulePath string, dir GoModuleDir, trees []SharedTree) []Source {
	if trees == nil {
		trees = DefaultSources(root)
	}
	if dir == nil {
		dir = CachedGoListDir()
	}
	out := []Source{AppModules{Root: root, ModulePath: modulePath}}
	for _, t := range trees {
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

// Validate checks the source declaration without accessing the network or module cache.
func (t SharedTree) Validate() error {
	if err := module.CheckPath(t.Module); err != nil {
		return err
	}
	if !strings.HasPrefix(t.WebPrefix, "@") || !strings.HasSuffix(t.WebPrefix, "/") || strings.ContainsAny(t.WebPrefix, " \\\t\n") {
		return fmt.Errorf("web_prefix must be an @-prefixed module specifier ending in /")
	}
	if t.Catalog != "" && !filepath.IsLocal(t.Catalog) {
		return fmt.Errorf("catalog must be a relative path inside the source")
	}
	return nil
}

// LoadCollection reads the catalog from the app-selected checkout, never the CLI's embedded catalog.
func LoadCollection(dir string, tree SharedTree) (*modulecatalog.ModulesFile, error) {
	if err := tree.Validate(); err != nil {
		return nil, err
	}
	catalogPath, err := SourcePath(dir, tree.Catalog)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		return nil, err
	}
	var f modulecatalog.ModulesFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", tree.Catalog, err)
	}
	seen := map[string]bool{}
	for _, m := range f.Modules {
		if !gen.ValidID(m.ID) || seen[m.ID] {
			return nil, fmt.Errorf("%s: invalid or duplicate module %q", tree.Catalog, m.ID)
		}
		seen[m.ID] = true
		if m.Package != tree.Module+"/modules/"+m.ID {
			return nil, fmt.Errorf("%s: module %s package is outside its declared tree", tree.Catalog, m.ID)
		}
		if m.Web != "" && m.Web != "modules/"+m.ID+"/web/index.tsx" {
			return nil, fmt.Errorf("%s: module %s web entry must follow modules/<id>/web/index.tsx", tree.Catalog, m.ID)
		}
		for _, item := range m.RegistryItems {
			if !gen.ValidID(item) {
				return nil, fmt.Errorf("%s: invalid registry item %q", tree.Catalog, item)
			}
		}
	}
	return &f, nil
}
