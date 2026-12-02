package manifold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/inventory"
)

// The catalog: what can go into an app (shared collection modules, presets, version lines).

// CatalogChanged is published when a catalog build starts and when it ends.
const CatalogChanged = "manifold.catalog"

// CatalogStoreFile is the last good catalog, in the module's data directory.
const CatalogStoreFile = "catalog.json"

// CatalogSnapshot is GET /catalog: the cached catalog (null before the first build) and the
// cache's state.
type CatalogSnapshot struct {
	Catalog *catalog.Catalog `json:"catalog"`
	State   catalog.State    `json:"state"`
}

// newCatalogService makes the catalog service at Start, over a source of the version line;
// tests replace it.
var newCatalogService = func(line func(context.Context) (inventory.Line, error)) *catalog.Service {
	return catalog.NewService(catalog.Config{Line: line})
}

// catalogs are the started modules' catalog services. (mod is declared in manifold.go; the
// catalog keeps its state here rather than in a field of it.)
var catalogs = struct {
	sync.Mutex
	by map[*mod]*catalog.Service
}{by: map[*mod]*catalog.Service{}}

func (m *mod) catalogSvc() *catalog.Service {
	catalogs.Lock()
	defer catalogs.Unlock()
	return catalogs.by[m]
}

// startCatalog registers the catalog's routes and services at Start. The catalog is built
// when it is first asked for, not at Start: it needs the inventory's version line, and the
// inventory warms up first.
func (m *mod) startCatalog(h module.Host) {
	svc := newCatalogService(m.catalogLine).WithStore(filepath.Join(h.DataDir(), CatalogStoreFile))
	svc.OnStart(func() { h.Events().Publish(CatalogChanged, map[string]any{"refreshing": true}) })
	svc.OnBuilt(func(c *catalog.Catalog, err error) {
		data := map[string]any{"refreshing": false}
		if err != nil {
			data["error"] = err.Error()
		} else {
			data["generated_at"], data["modules"], data["presets"] = c.GeneratedAt, len(c.SurfaceModules), len(c.Presets)
		}
		h.Events().Publish(CatalogChanged, data)
	})
	catalogs.Lock()
	catalogs.by[m] = svc
	catalogs.Unlock()

	// Like GET /apps: what is cached, at once; a stale cache, or one from an older line than
	// the inventory's, starts a rebuild in the background and CatalogChanged says when it lands.
	h.Handle("GET /catalog", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		st := svc.Revalidate(m.catalogBehind(svc))
		c, _ := svc.Peek()
		writeJSON(w, http.StatusOK, CatalogSnapshot{Catalog: c, State: st})
	}))
	h.Handle("POST /catalog/refresh", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusAccepted, svc.Revalidate(true))
	}))
}

// stopCatalog releases what startCatalog holds.
func (m *mod) stopCatalog() {
	catalogs.Lock()
	svc := catalogs.by[m]
	delete(catalogs.by, m)
	catalogs.Unlock()
	if svc != nil {
		svc.Close()
	}
}

// catalogLine is the version line a catalog is built on: the cached inventory's, else the one
// an inventory build (shared with any already running) reads.
func (m *mod) catalogLine(ctx context.Context) (inventory.Line, error) {
	if m.svc == nil {
		return inventory.Line{}, errors.New("manifold: not started")
	}
	if inv, _ := m.svc.Peek(); inv != nil {
		return inv.Line, nil
	}
	inv, err := m.svc.Get(ctx, false)
	if err != nil {
		return inventory.Line{}, err
	}
	return inv.Line, nil
}

// catalogBehind reports whether the cached catalog was built on another line than the cached
// inventory's (a Surface release since).
func (m *mod) catalogBehind(svc *catalog.Service) bool {
	c, st := svc.Peek()
	if c == nil || st.Refreshing || m.svc == nil {
		return false
	}
	inv, _ := m.svc.Peek()
	return inv != nil && inv.Line.Surface != "" && (inv.Line.Surface != c.Line.Surface || inv.Line.Substrate != c.Line.Substrate)
}

// getCatalog is the tool's read: any cached catalog answers at once, even a stale one (a
// rebuild starts in the background); only an empty cache waits for a build.
func (m *mod) getCatalog(ctx context.Context) (*catalog.Catalog, catalog.State, error) {
	svc := m.catalogSvc()
	if svc == nil {
		return nil, catalog.State{}, errors.New("manifold: not started")
	}
	if c, _ := svc.Peek(); c != nil {
		st := svc.Revalidate(m.catalogBehind(svc))
		return c, st, nil
	}
	// The build is shared and cached: a caller that goes away must not cancel it for others.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), catalog.BuildTimeout)
	defer cancel()
	c, err := svc.Get(ctx, false)
	_, st := svc.Peek()
	return c, st, err
}

// CatalogSummary is manifold_catalog's answer without arguments: enough for a model to choose.
type CatalogSummary struct {
	GeneratedAt time.Time `json:"generated_at"`
	// Surface and Substrate are the line the presets were read at.
	Surface   string `json:"surface"`
	Substrate string `json:"substrate"`
	// ModulesFrom is the Surface release the module list was generated from (this build's pin).
	ModulesFrom string             `json:"modules_from"`
	Modules     []CatalogModuleRow `json:"modules"`
	Presets     []CatalogPresetRow `json:"presets"`
	Stale       bool               `json:"stale,omitempty"`
	Errors      []string           `json:"errors,omitempty"`
	Next        string             `json:"next"`
}

// CatalogModuleRow is one Surface module in the summary.
type CatalogModuleRow struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Views    int    `json:"views"`
	Tools    int    `json:"tools"`
	Commands int    `json:"commands"`
}

// CatalogPresetRow is one preset in the summary.
type CatalogPresetRow struct {
	ID        string   `json:"id"`
	Source    string   `json:"source"`
	Version   string   `json:"version"`
	LayerOnly bool     `json:"layer_only,omitempty"`
	Required  []string `json:"required_inputs"`
}

// SummarizeCatalog is the short form of a catalog.
func SummarizeCatalog(c *catalog.Catalog, st catalog.State) CatalogSummary {
	_, from, _ := catalog.SurfaceModules()
	s := CatalogSummary{
		GeneratedAt: c.GeneratedAt, Surface: c.Line.Surface, Substrate: c.Line.Substrate, ModulesFrom: from,
		Modules: []CatalogModuleRow{}, Presets: []CatalogPresetRow{}, Stale: st.Stale, Errors: c.Errors,
		Next: `manifold_catalog with {"module":"<id>"} gives one module's views, commands, tools and settings; {"preset":"<id>"} gives one preset's inputs and what it composes.`,
	}
	for _, md := range c.SurfaceModules {
		s.Modules = append(s.Modules, CatalogModuleRow{ID: md.ID, Title: md.Title, Views: len(md.Views), Tools: len(md.Tools), Commands: len(md.Commands)})
	}
	for _, p := range c.Presets {
		s.Presets = append(s.Presets, CatalogPresetRow{ID: p.ID, Source: p.Source, Version: p.Version, LayerOnly: p.LayerOnly, Required: p.RequiredInputs()})
	}
	return s
}

type catalogArgs struct {
	Module string `json:"module"`
	Preset string `json:"preset"`
	Source string `json:"source"`
}

// catalogTools are the catalog's agent tools.
func (m *mod) catalogTools() []module.Tool {
	return []module.Tool{{
		Name: "manifold_catalog", Level: module.LevelRead,
		Description: "What can go into a Manifold app: every Surface module (id, title, how many views, tools and commands), the presets an app can be scaffolded from " +
			"(Surface's preset pack at the current Surface tag and Folio's bundled presets at the Substrate commit it pins: id, source, version and required inputs) and the current version line. " +
			"With module: one Surface module in full (its views, commands, tools with their levels, and settings). With preset: one preset in full (its inputs with types, defaults and allowed values, " +
			"and the presets it composes); source (surface or folio) picks one when both have the id. Answers from the cache.",
		Input: json.RawMessage(`{"type":"object","properties":{` +
			`"module":{"type":"string","description":"A Surface module id (notes, align): that module in full."},` +
			`"preset":{"type":"string","description":"A preset id (surface-desk, go-lib): that preset in full."},` +
			`"source":{"type":"string","enum":["surface","folio"],"description":"With preset: which source's preset."}}}`),
		Describe: func(in json.RawMessage) string {
			var a catalogArgs
			_ = json.Unmarshal(in, &a)
			switch {
			case a.Module != "":
				return "Show the Surface module " + a.Module
			case a.Preset != "":
				return "Show the preset " + a.Preset
			}
			return "Show the Manifold catalog"
		},
		Run: func(ctx context.Context, _ module.Host, in json.RawMessage) (any, error) {
			var a catalogArgs
			if len(in) > 0 {
				if err := json.Unmarshal(in, &a); err != nil {
					return nil, err
				}
			}
			a.Module, a.Preset, a.Source = strings.TrimSpace(a.Module), strings.TrimSpace(a.Preset), strings.TrimSpace(a.Source)
			if a.Module != "" && a.Preset != "" {
				return nil, errors.New("give module or preset, not both")
			}
			if a.Module != "" {
				// The modules are this build's, embedded: no need to wait for a catalog.
				md, ok := catalog.FindModule(a.Module)
				if !ok {
					mods, _, _ := catalog.SurfaceModules()
					ids := make([]string, 0, len(mods))
					for _, x := range mods {
						ids = append(ids, x.ID)
					}
					return nil, fmt.Errorf("no Surface module %q; there are: %s", a.Module, strings.Join(ids, ", "))
				}
				return md, nil
			}
			c, st, err := m.getCatalog(ctx)
			if err != nil {
				return nil, err
			}
			if a.Preset == "" {
				return SummarizeCatalog(c, st), nil
			}
			found := c.FindPresets(a.Preset, a.Source)
			switch len(found) {
			case 1:
				return found[0], nil
			case 0:
				return nil, fmt.Errorf("no preset %q in the catalog (manifold_catalog lists them)", a.Preset)
			}
			srcs := make([]string, 0, len(found))
			for _, p := range found {
				srcs = append(srcs, p.Source)
			}
			return nil, fmt.Errorf("preset %q is in %s: give source to pick one", a.Preset, strings.Join(srcs, " and "))
		},
	}}
}

// catalogViews are the catalog's desk views.
func catalogViews() []module.View {
	return []module.View{{
		ID: "manifold.catalog", Title: "Catalog", Icon: "library", Width: 1000, Height: 680, Menu: true, Bare: true,
		Render: module.Component("manifold/catalog"),
		Describe: func(context.Context, module.Host, module.Window) (module.WindowContext, error) {
			return module.WindowContext{Kind: "data", Ref: "manifold:catalog"}, nil
		},
	}}
}
