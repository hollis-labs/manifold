package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	gen "github.com/hollis-labs/surface/generate"
)

// SourceDeclaration is the portable result of resolving a manifest. Go and web generation
// use Modules; frontend tooling can use Sources without embedding machine-specific paths.
// RegistryItems contains only the selected collection modules' requirements. The app's
// installed page package supplies its own requirements when installing the registry.
type SourceDeclaration struct {
	Sources       []SharedTree `json:"sources"`
	Modules       []ModuleRef  `json:"modules"`
	RegistryItems []string     `json:"registryItems"`
}

func declaration(trees []SharedTree, mods []gen.Module, sources []Source) (SourceDeclaration, error) {
	d := SourceDeclaration{Sources: trees, Modules: []ModuleRef{}, RegistryItems: []string{}}
	selected := map[string]bool{}
	for _, m := range mods {
		selected[m.Import] = true
		d.Modules = append(d.Modules, ModuleRef{ID: m.ID, Import: m.Import, Web: m.Web})
	}
	items := map[string]bool{}
	for _, source := range sources {
		s, ok := source.(*SharedSource)
		if !ok {
			continue
		}
		for _, m := range mods {
			if s.Tree.Catalog == "" || !strings.HasPrefix(m.Import, s.Tree.Module+"/modules/") {
				continue
			}
			entry, found, err := s.Lookup(m.ID)
			if err != nil {
				return d, err
			}
			if !found || entry.Import != m.Import {
				return d, fmt.Errorf("module %s is absent from declared collection %s", m.ID, s.Tree.Module)
			}
		}
		if s.catalog == nil {
			continue
		}
		for _, m := range s.catalog.Modules {
			if !selected[m.Package] {
				continue
			}
			for _, item := range m.RegistryItems {
				items[item] = true
			}
		}
	}
	for item := range items {
		d.RegistryItems = append(d.RegistryItems, item)
	}
	sort.Strings(d.RegistryItems)
	return d, nil
}

// WriteSources writes the source declaration beside the generated web entry. An omitted
// sources key retains the legacy generator's outputs, until the app opts into explicit sources.
func (r *Result) WriteSources() error {
	file := filepath.Join(r.Root, "web", "src", "generated", r.App.Name+".sources.json")
	if r.Sources.Sources == nil {
		err := os.Remove(file)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	raw, err := json.MarshalIndent(r.Sources, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Join(r.Root, "web", "src", "generated")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, append(raw, '\n'), 0o644)
}

// RequiredRegistryItems unions selected collection requirements with metadata from the page package
// installed by this app. surface-ui add resolves these roots' transitive registry dependencies.
// It never consults a live module Registry or the CLI build's npm packages.
func (d SourceDeclaration) RequiredRegistryItems(root string) ([]string, error) {
	dir := filepath.Join(root, "node_modules", "@hollis-labs", "surface-page")
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, fmt.Errorf("read app-selected surface-page: %w", err)
	}
	var pkg struct {
		Surface struct {
			RegistryItems string `json:"registryItems"`
		} `json:"surface"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return nil, err
	}
	if !filepath.IsLocal(pkg.Surface.RegistryItems) {
		return nil, fmt.Errorf("app-selected surface-page must advertise a relative surface.registryItems path")
	}
	itemsPath, err := SourcePath(dir, pkg.Surface.RegistryItems)
	if err != nil {
		return nil, err
	}
	raw, err = os.ReadFile(itemsPath)
	if err != nil {
		return nil, err
	}
	var page []string
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, err
	}
	items := map[string]bool{}
	for _, item := range append(page, d.RegistryItems...) {
		if !gen.ValidID(item) {
			return nil, fmt.Errorf("invalid registry item %q", item)
		}
		items[item] = true
	}
	out := make([]string, 0, len(items))
	for item := range items {
		out = append(out, item)
	}
	sort.Strings(out)
	return out, nil
}

// GenModules is the source declaration's explicit module selection for the generator.
func (d SourceDeclaration) GenModules() []gen.Module {
	out := make([]gen.Module, 0, len(d.Modules))
	for _, m := range d.Modules {
		out = append(out, gen.Module{ID: m.ID, Import: m.Import, Web: m.Web})
	}
	return out
}
