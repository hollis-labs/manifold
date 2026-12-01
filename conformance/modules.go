package conformance

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/internal/modsource"
	"github.com/hollis-labs/manifold/manifest"
)

// surfaceModules is where Surface's modules live: a plain id that is not the app's own is one.
const surfaceModules = "github.com/hollis-labs/surface/modules/"

// SurfaceCoreViews are the views Surface's core registers in every app (core/internal/kernel
// builtin.go, coreViews). TestSurfaceCoreViews checks them against the Surface go.mod pins.
var SurfaceCoreViews = []string{
	"surface.settings", "surface.layouts", "surface.marks", "surface.requests", "surface.cards",
	"surface.activity", "surface.workflows", "surface.context", "surface.cite", "surface.gallery",
}

// Module sources.
const (
	sourceLocal    = "local"
	sourceSurface  = "surface"
	sourceExternal = "external"
)

// resolved is one module of the app's set and what is known of its manifest.
type resolved struct {
	Ref    manifest.ModuleRef
	Source string
	// Dir is the app module's directory in the repository (local only).
	Dir    string
	Import string

	// Views are its view ids, when ViewsKnown; Why says why they are not.
	Views      []string
	ViewsKnown bool
	Why        string
	// Store says it declares a store; StoreHow says how that is known.
	Store    bool
	StoreHow string
	Kinds    []string
}

// expandAndResolve expands the module set (manifest.valid) and resolves each module
// (modules.resolve), reading every module's manifest: Surface's from the catalog, the app's own
// from its Go source. It is false when the set cannot be expanded or a module not resolved.
func (c *checker) expandAndResolve() bool {
	refs, warnings, err := manifest.Expand(c.m, *c.opts.Core)
	c.notes = append(c.notes, warnings...)
	if err != nil {
		for _, p := range manifest.Problems(err) {
			c.add(CheckManifestValid, Error, "%v", p)
		}
		c.stopped = "the module set does not expand"
		return false
	}
	c.add(CheckManifestValid, OK, "%s parses and expands to %s", path.Base(c.manPath), plural(len(refs), "module"))

	byID := map[string]catalog.Module{}
	for _, m := range c.opts.Modules {
		byID[m.ID] = m
	}
	byPkg := map[string]catalog.Module{}
	for _, m := range c.opts.Modules {
		byPkg[m.Package] = m
	}

	var missing []string
	for _, ref := range refs {
		r := &resolved{Ref: ref}
		local := path.Join(c.goRoot, "modules", ref.ID)
		switch {
		case ref.Import != "":
			r.Import = ref.Import
			if m, ok := byPkg[ref.Import]; ok {
				r.Source = sourceSurface
				c.fromCatalog(r, m)
			} else if c.modPath != "" && strings.HasPrefix(ref.Import, c.modPath+"/") {
				r.Source = sourceLocal
				r.Dir = path.Join(c.goRoot, strings.TrimPrefix(ref.Import, c.modPath+"/"))
				c.fromSource(r)
			} else {
				r.Source = sourceExternal
				r.Why = "an external module (" + ref.Import + "): its manifest is not read"
				r.StoreHow = "unknown (external module)"
			}
		case c.hasDir(local):
			r.Source, r.Dir = sourceLocal, local
			if c.modPath != "" {
				r.Import = c.modPath + "/modules/" + ref.ID
			}
			c.fromSource(r)
		default:
			m, ok := byID[ref.ID]
			if !ok || !strings.HasPrefix(m.Package, surfaceModules) {
				missing = append(missing, ref.ID)
				continue
			}
			r.Source, r.Import = sourceSurface, m.Package
			c.fromCatalog(r, m)
		}
		c.mods = append(c.mods, r)
	}
	for _, id := range missing {
		c.add(CheckModulesResolve, Error, "module %s is neither the app's modules/%s nor one of Surface's modules (the catalog, at Surface %s); name its import in add if it lives elsewhere", id, id, c.surfaceV)
	}
	if len(missing) > 0 {
		c.stopped = "a module does not resolve"
		return false
	}
	var local, surface, external int
	for _, r := range c.mods {
		switch r.Source {
		case sourceLocal:
			local++
		case sourceSurface:
			surface++
		default:
			external++
		}
	}
	c.add(CheckModulesResolve, OK, "%s of the app, %d of Surface, %d external", plural(local, "module"), surface, external)
	return true
}

func (c *checker) hasDir(dir string) bool {
	prefix := dir + "/"
	i := sort.SearchStrings(c.list, prefix)
	return i < len(c.list) && strings.HasPrefix(c.list[i], prefix)
}

func (c *checker) fromCatalog(r *resolved, m catalog.Module) {
	r.ViewsKnown = true
	for _, v := range m.Views {
		r.Views = append(r.Views, v.ID)
	}
	r.Store, r.Kinds = m.Store, m.Kinds
	r.StoreHow = "its manifest (the catalog, Surface " + c.surfaceV + ")"
}

// fromSource reads an app module's manifest from the Go files of its directory. A store is
// known from the manifest; when the manifest cannot be read, a migrations/ directory of .sql
// files says the module has one (the heuristic).
func (c *checker) fromSource(r *resolved) {
	var files []modsource.File
	for _, p := range c.list {
		if path.Dir(p) != r.Dir || !modsource.IsSource(path.Base(p)) {
			continue
		}
		raw, err := c.repo.Read(c.ctx, p)
		if err != nil {
			r.Why = "cannot read " + p + ": " + err.Error()
			break
		}
		files = append(files, modsource.File{Name: p, Src: raw})
	}
	if r.Why == "" && len(files) == 0 {
		r.Why = "no Go files in " + r.Dir
	}
	if r.Why == "" {
		m, warnings, err := modsource.FromFiles(files, r.Import)
		switch {
		case err != nil:
			r.Why = "its manifest could not be read from source: " + err.Error()
		default:
			r.Store, r.Kinds = m.Store, m.Kinds
			r.StoreHow = "its manifest (Go source)"
			for _, v := range m.Views {
				r.Views = append(r.Views, v.ID)
			}
			r.ViewsKnown = true
			for _, w := range warnings {
				if strings.HasPrefix(w, "Views") {
					r.ViewsKnown = false
					r.Why = "its views are not all literals (" + w + ")"
					break
				}
			}
		}
	}
	if r.StoreHow == "" {
		migrations := r.Dir + "/migrations/"
		for _, p := range c.list {
			if strings.HasPrefix(p, migrations) && strings.HasSuffix(p, ".sql") {
				r.Store = true
				break
			}
		}
		r.StoreHow = "a heuristic (no readable manifest; a store if " + migrations + "*.sql exists)"
	}
}

// checkViews is views.known and views.exist.
func (c *checker) checkViews() {
	all := map[string]bool{}
	for _, v := range SurfaceCoreViews {
		all[v] = true
	}
	var unknown []string
	for _, r := range c.mods {
		if !r.ViewsKnown {
			unknown = append(unknown, r.Ref.ID)
			c.add(CheckViewsKnown, Warn, "module %s: unknown views: %s", r.Ref.ID, r.Why)
			continue
		}
		for _, v := range r.Views {
			all[v] = true
		}
	}
	if len(unknown) == 0 {
		c.add(CheckViewsKnown, OK, "the views of every module are known (%s)", plural(len(c.mods), "module"))
	}

	type named struct{ where, view string }
	var refs []named
	if c.m.Home != "" {
		refs = append(refs, named{"home", c.m.Home})
	}
	if c.m.Menu != nil {
		for _, it := range c.m.Menu.Items {
			refs = append(refs, named{"menu.items", it.View})
		}
		for _, p := range c.m.Menu.Pins {
			refs = append(refs, named{"menu.pins", p.View})
		}
	}
	for _, v := range c.m.DevOnly {
		refs = append(refs, named{"dev_only", v})
	}
	bad := 0
	for _, n := range refs {
		if all[n.view] {
			continue
		}
		bad++
		if len(unknown) > 0 {
			c.add(CheckViewsExist, Warn, "%s: view %s is not among the known views (the views of %s are unknown)", n.where, n.view, joinQuoted(unknown))
		} else {
			c.add(CheckViewsExist, Error, "%s: view %s does not exist: no module of the app and no Surface core view has it", n.where, n.view)
		}
	}
	if bad == 0 {
		if len(refs) == 0 {
			c.add(CheckViewsExist, OK, "the manifest names no views (home, menu, dev_only)")
		} else {
			c.add(CheckViewsExist, OK, "every view named in home, menu and dev_only exists (%s)", plural(len(refs), "view"))
		}
	}
}

// checkWeb is web.entry: an app module with views has its page at modules/<id>/web/index.tsx.
func (c *checker) checkWeb() {
	n := 0
	bad := 0
	for _, r := range c.mods {
		if r.Source != sourceLocal {
			continue
		}
		n++
		conv := "modules/" + r.Ref.ID + "/web/index.tsx"
		has := c.paths[path.Join(c.goRoot, conv)]
		switch {
		case r.Ref.Web != "" && r.Ref.Web != conv:
			bad++
			c.add(CheckWebEntry, Warn, "module %s names its page explicitly (web: %s); the convention is %s", r.Ref.ID, r.Ref.Web, conv)
		case r.Ref.Web != "" || has:
		case r.ViewsKnown && len(r.Views) == 0:
		case r.ViewsKnown:
			bad++
			c.add(CheckWebEntry, Error, "module %s has views (%s) but no %s", r.Ref.ID, joinQuoted(r.Views), conv)
		default:
			bad++
			c.add(CheckWebEntry, Warn, "module %s has no %s, and its views are unknown", r.Ref.ID, conv)
		}
	}
	if bad == 0 {
		c.add(CheckWebEntry, OK, "every app module with views has modules/<id>/web/index.tsx (%s)", plural(n, "app module"))
	}
}

// checkKinds is kinds.core: every core module in the set declares an item kind.
func (c *checker) checkKinds() {
	core := map[string]bool{}
	for _, id := range c.opts.Core.IDs() {
		core[id] = true
	}
	var in, none []string
	for _, r := range c.mods {
		if !core[r.Ref.ID] {
			continue
		}
		in = append(in, r.Ref.ID)
		if len(r.Kinds) == 0 {
			none = append(none, r.Ref.ID)
		}
	}
	switch {
	case len(in) == 0:
		c.add(CheckKinds, OK, "no core modules in the set")
	case len(none) > 0:
		c.add(CheckKinds, Warn, "core modules without an item kind (Manifest.Kinds) for their single-item views: %s. "+
			"Manifest.Kinds is Surface PR #122, not released yet: a warning until the module move lands", joinQuoted(none))
	default:
		c.add(CheckKinds, OK, "every core module declares an item kind (%s)", plural(len(in), "core module"))
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
