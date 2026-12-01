package manifest

import (
	"errors"
	"fmt"

	gen "github.com/hollis-labs/surface/generate"

	"github.com/hollis-labs/manifold/modules"
)

// CoreSet is Manifold's core module set (modules/core.yaml), in start order.
type CoreSet struct {
	Modules []CoreModule `yaml:"modules"`
}

// CoreModule is one module of the core set.
type CoreModule struct {
	ID string `yaml:"id"`
	// Available false marks a core module that does not exist yet: expansion skips it with a
	// warning. Nil (the key left out) means available.
	Available *bool `yaml:"available,omitempty"`
	// Note says why a module is not available yet, in the warning.
	Note string `yaml:"note,omitempty"`
}

// IsAvailable reports whether the module exists and is compiled into apps with the core set.
func (c CoreModule) IsAvailable() bool { return c.Available == nil || *c.Available }

// ParseCore reads a core set strictly and checks its ids.
func ParseCore(raw []byte) (CoreSet, error) {
	var c CoreSet
	if err := decodeStrict(raw, &c); err != nil {
		return CoreSet{}, fmt.Errorf("core.yaml: %w", err)
	}
	if len(c.Modules) == 0 {
		return CoreSet{}, errors.New("core.yaml: no modules")
	}
	seen := map[string]bool{}
	for _, m := range c.Modules {
		if !gen.ValidID(m.ID) {
			return CoreSet{}, fmt.Errorf("core.yaml: module id %q is not valid", m.ID)
		}
		if seen[m.ID] {
			return CoreSet{}, fmt.Errorf("core.yaml: %s is listed twice", m.ID)
		}
		seen[m.ID] = true
	}
	return c, nil
}

// DefaultCore is Manifold's core set, modules/core.yaml as compiled in. A core.yaml that does
// not parse is a bug in this repository, caught by its tests.
func DefaultCore() CoreSet {
	c, err := ParseCore(modules.CoreYAML)
	if err != nil {
		panic(err)
	}
	return c
}

// IDs are the core set's module ids, available or not, in order.
func (c CoreSet) IDs() []string {
	out := make([]string, len(c.Modules))
	for i, m := range c.Modules {
		out[i] = m.ID
	}
	return out
}

// Expand is the app's module set, in start order: the core set (for core: default) minus what
// is removed and minus the core modules not available yet (each skipped with a warning), then
// the added modules in the order they are listed. A module the manifest adds twice identically
// is kept once, with a warning.
//
// Errors, all reported together:
//   - removing a module that is not in the set (the core set for core: default, plus add);
//   - adding a module the core set already has (with core: default);
//   - adding a module twice with different sources, or both adding and removing it;
//   - an empty set.
//
// Reasons (remove, core: none, auth: off) are checked by Validate.
func Expand(m *Manifest, core CoreSet) (refs []ModuleRef, warnings []string, err error) {
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	useCore := m.Modules.Core != CoreNone

	inCore := map[string]bool{}
	if useCore {
		for _, c := range core.Modules {
			inCore[c.ID] = true
		}
	}
	added := map[string]ModuleRef{}
	for _, a := range m.Modules.Add {
		added[a.ID] = a
	}
	removed := map[string]bool{}
	for _, r := range m.Modules.Remove {
		removed[r.ID] = true
		_, isAdded := added[r.ID]
		switch {
		case isAdded:
			fail("modules: %s is both added and removed", r.ID)
		case !inCore[r.ID] && useCore:
			fail("modules.remove: %s is not in the module set (the core set is %v, and add does not list it)", r.ID, core.IDs())
		case !inCore[r.ID]:
			fail("modules.remove: %s is not in the module set (core: none, and add does not list it)", r.ID)
		}
	}

	if useCore {
		for _, c := range core.Modules {
			if removed[c.ID] {
				continue
			}
			if !c.IsAvailable() {
				w := "core module " + c.ID + " is not available yet, so it is skipped"
				if c.Note != "" {
					w += " (" + c.Note + ")"
				}
				warnings = append(warnings, w)
				continue
			}
			refs = append(refs, ModuleRef{ID: c.ID})
		}
	}
	seen := map[string]ModuleRef{}
	for _, a := range m.Modules.Add {
		if inCore[a.ID] {
			fail("modules.add: %s is already in the core set (core: default); leave it out of add", a.ID)
			continue
		}
		if prev, ok := seen[a.ID]; ok {
			if prev != a {
				fail("modules.add: %s is listed twice, with different sources", a.ID)
			} else {
				warnings = append(warnings, "modules.add: "+a.ID+" is listed twice; it is kept once")
			}
			continue
		}
		seen[a.ID] = a
		if removed[a.ID] {
			continue
		}
		refs = append(refs, a)
	}
	if len(errs) == 0 && len(refs) == 0 {
		fail("modules: the module set is empty; an app needs at least one module")
	}
	if err := errors.Join(errs...); err != nil {
		return nil, warnings, err
	}
	return refs, warnings, nil
}
