package manifold

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/inventory"
)

func testCatalog(line inventory.Line) *catalog.Catalog {
	mods, _, _ := catalog.SurfaceModules()
	return &catalog.Catalog{
		GeneratedAt:    time.Now().UTC(),
		Line:           line,
		SurfaceModules: mods,
		Presets: []catalog.Preset{
			{ID: "surface-desk", Version: "0.1.0", Source: catalog.SourceSurface, Repo: catalog.SurfaceRepo, Path: "scaffolding/presets/surface-desk", Ref: line.Surface,
				Composes: []string{"surface-ui"}, Inputs: []catalog.Input{{Name: "repo_name", Type: "string", Required: true}, {Name: "port", Type: "string", Default: "8300"}}},
			{ID: "agent-dir", Version: "0.1.0", Source: catalog.SourceSurface, Composes: []string{}, Inputs: []catalog.Input{}},
			{ID: "agent-dir", Version: "0.2.0", Source: catalog.SourceFolio, Composes: []string{}, Inputs: []catalog.Input{}},
			{ID: "go-lib", Version: "0.3.0", Source: catalog.SourceFolio, LayerOnly: false, Composes: []string{"go-baseline"}, Inputs: []catalog.Input{}},
		},
	}
}

// fakeCatalog makes the catalog service build testCatalog over the module's own line source,
// counting builds; gate, when set, holds every build until it is closed.
func fakeCatalog(t *testing.T, gate chan struct{}) *atomic.Int32 {
	t.Helper()
	var builds atomic.Int32
	old := newCatalogService
	newCatalogService = func(line func(context.Context) (inventory.Line, error)) *catalog.Service {
		return catalog.NewServiceFunc(func(ctx context.Context) (*catalog.Catalog, error) {
			builds.Add(1)
			if gate != nil {
				select {
				case <-gate:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			l, err := line(ctx)
			if err != nil {
				return nil, err
			}
			return testCatalog(l), nil
		})
	}
	t.Cleanup(func() { newCatalogService = old })
	return &builds
}

// catalogIdle waits until no catalog build runs and every one that started has said it ended.
func catalogIdle(t *testing.T, h *moduletest.Host, m *mod) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, st := m.catalogSvc().Peek(); !st.Refreshing && catalogTopics(h)%2 == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a catalog build never finished")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func catalogTopics(h *moduletest.Host) int {
	n := 0
	for _, topic := range h.Bus.Topics() {
		if topic == CatalogChanged {
			n++
		}
	}
	return n
}

func TestCatalogRoutes(t *testing.T) {
	builds := fakeCatalog(t, nil)
	h, _, m := start(t)

	// Nothing is built at Start: the first GET answers at once with no catalog and starts one.
	if catalogTopics(h) != 0 || builds.Load() != 0 {
		t.Fatalf("a catalog was built at Start: %d builds", builds.Load())
	}
	code, body := h.Do(http.MethodGet, "/catalog", "")
	var snap CatalogSnapshot
	if code != 200 || json.Unmarshal([]byte(body), &snap) != nil || snap.Catalog != nil || !snap.State.Stale || !snap.State.Refreshing ||
		!strings.Contains(body, `"catalog":null`) {
		t.Fatalf("first GET /catalog: %d %s", code, body)
	}
	catalogIdle(t, h, m)
	code, body = h.Do(http.MethodGet, "/catalog", "")
	snap = CatalogSnapshot{}
	if code != 200 || json.Unmarshal([]byte(body), &snap) != nil || snap.Catalog == nil || snap.State.Stale || snap.State.Refreshing || snap.State.BuiltAt.IsZero() {
		t.Fatalf("GET /catalog: %d %s", code, body)
	}
	// Built on the inventory's line.
	if c := snap.Catalog; c.Line.Surface != "v0.27.3" || len(c.Presets) != 4 || len(c.SurfaceModules) == 0 {
		t.Errorf("catalog: line %+v, %d presets, %d modules", c.Line, len(c.Presets), len(c.SurfaceModules))
	}
	for _, key := range []string{`"generated_at":`, `"surface_modules":[`, `"presets":[`, `"layer_only":`, `"state":{"built_at":`, `"stale":false`, `"refreshing":false`} {
		if !strings.Contains(body, key) {
			t.Errorf("GET /catalog lacks %s", key)
		}
	}
	if builds.Load() != 1 || catalogTopics(h) != 2 {
		t.Errorf("%d builds, %d catalog events", builds.Load(), catalogTopics(h))
	}
	info, err := os.Stat(filepath.Join(h.DataDir(), CatalogStoreFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("store: %v %v", info, err)
	}

	code, body = h.Do(http.MethodPost, "/catalog/refresh", "")
	if code != http.StatusAccepted || !strings.Contains(body, `"refreshing":true`) || !strings.Contains(body, `"stale":false`) {
		t.Errorf("POST /catalog/refresh: %d %s", code, body)
	}
	catalogIdle(t, h, m)
	if builds.Load() != 2 || catalogTopics(h) != 4 {
		t.Errorf("after refresh: %d builds, %d catalog events", builds.Load(), catalogTopics(h))
	}
	if code, _ := h.Do(http.MethodPost, "/catalog", ""); code != http.StatusMethodNotAllowed {
		t.Errorf("POST /catalog: %d", code)
	}
	if code, _ := h.Do(http.MethodGet, "/catalog/refresh", ""); code != http.StatusMethodNotAllowed {
		t.Errorf("GET /catalog/refresh: %d", code)
	}
}

// The events say when a build starts and how it ended.
func TestCatalogEvents(t *testing.T) {
	fakeCatalog(t, nil)
	h, _, m := start(t)
	var mu sync.Mutex
	var got []map[string]any
	h.Bus.Subscribe(CatalogChanged, func(e module.Event) {
		mu.Lock()
		defer mu.Unlock()
		var d map[string]any
		if json.Unmarshal(e.Data, &d) == nil {
			got = append(got, d)
		}
	})
	h.Do(http.MethodPost, "/catalog/refresh", "")
	catalogIdle(t, h, m)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0]["refreshing"] != true || got[1]["refreshing"] != false || got[1]["presets"] != float64(4) || got[1]["generated_at"] == nil {
		t.Errorf("events: %v", got)
	}
}

// A view never waits for a build: a stored catalog answers while the build hangs, and the
// tool answers from it too.
func TestCatalogNeverWaits(t *testing.T) {
	gate := make(chan struct{})
	builds := fakeCatalog(t, gate)
	old := newService
	newService = func() *inventory.Service {
		return inventory.NewServiceFunc(func(context.Context) (*inventory.Inventory, error) { return testInventory(), nil })
	}
	t.Cleanup(func() { newService = old })

	stored := testCatalog(testInventory().Line)
	stored.GeneratedAt = time.Now().Add(-2 * time.Hour).UTC()
	b, _ := json.Marshal(stored)
	m := &mod{}
	h := moduletest.New(t, m)
	if err := os.WriteFile(filepath.Join(h.DataDir(), CatalogStoreFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	defer close(gate)

	done := make(chan struct{})
	var code int
	var body string
	go func() { code, body = h.Do(http.MethodGet, "/catalog", ""); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("GET /catalog waited for the build")
	}
	var snap CatalogSnapshot
	if code != 200 || json.Unmarshal([]byte(body), &snap) != nil || snap.Catalog == nil ||
		!snap.Catalog.GeneratedAt.Equal(stored.GeneratedAt) || !snap.State.Stale || !snap.State.Refreshing {
		t.Fatalf("GET /catalog: %d %s", code, body)
	}
	out, err := h.Tool("manifold_catalog", "")
	if err != nil {
		t.Fatal(err)
	}
	if s := out.(CatalogSummary); !s.Stale || len(s.Presets) != 4 {
		t.Errorf("summary from the stale cache: %+v", s)
	}
	for i := 0; i < 500 && builds.Load() == 0; i++ { // the background build's goroutine may not have begun
		time.Sleep(time.Millisecond)
	}
	if builds.Load() != 1 {
		t.Errorf("%d builds started, want one", builds.Load())
	}
}

func TestCatalogTool(t *testing.T) {
	builds := fakeCatalog(t, nil)
	h, _, _ := start(t)

	// One module needs no catalog: the modules are embedded.
	out, err := h.Tool("manifold_catalog", `{"module":"notes"}`)
	if err != nil {
		t.Fatal(err)
	}
	if md := out.(catalog.Module); md.ID != "notes" || len(md.Tools) == 0 || md.Package != "github.com/hollis-labs/manifold-modules/modules/notes" {
		t.Errorf("notes: %+v", md)
	}
	if builds.Load() != 0 {
		t.Errorf("a module lookup built the catalog")
	}
	if _, err := h.Tool("manifold_catalog", `{"module":"nothing"}`); err == nil || !strings.Contains(err.Error(), "notes") {
		t.Errorf("unknown module: %v", err)
	}

	// The summary waits for the first build when nothing is cached.
	out, err = h.Tool("manifold_catalog", "")
	if err != nil {
		t.Fatal(err)
	}
	s := out.(CatalogSummary)
	mods, from, _ := catalog.SurfaceModules()
	if s.Surface != "v0.27.3" || s.ModulesFrom != from || len(s.Modules) != len(mods) || len(s.Presets) != 4 || s.Stale || s.Next == "" {
		t.Errorf("summary: %+v", s)
	}
	if p := s.Presets[0]; p.ID != "surface-desk" || p.Source != "surface" || len(p.Required) != 1 || p.Required[0] != "repo_name" {
		t.Errorf("preset row: %+v", p)
	}
	if b, _ := json.Marshal(s.Presets[1]); !strings.Contains(string(b), `"required_inputs":[]`) {
		t.Errorf("a preset with no required inputs: %s", b)
	}
	for _, row := range s.Modules {
		if row.ID == "notes" && (row.Tools == 0 || row.Views == 0) {
			t.Errorf("notes row: %+v", row)
		}
	}

	out, err = h.Tool("manifold_catalog", `{"preset":"surface-desk"}`)
	if err != nil {
		t.Fatal(err)
	}
	if p := out.(catalog.Preset); p.ID != "surface-desk" || len(p.Inputs) != 2 || p.Composes[0] != "surface-ui" {
		t.Errorf("surface-desk: %+v", p)
	}
	if _, err := h.Tool("manifold_catalog", `{"preset":"agent-dir"}`); err == nil || !strings.Contains(err.Error(), "give source") {
		t.Errorf("an ambiguous preset: %v", err)
	}
	if out, err := h.Tool("manifold_catalog", `{"preset":"agent-dir","source":"folio"}`); err != nil || out.(catalog.Preset).Version != "0.2.0" {
		t.Errorf("agent-dir from folio: %+v %v", out, err)
	}
	if _, err := h.Tool("manifold_catalog", `{"preset":"nothing"}`); err == nil {
		t.Error("an unknown preset was found")
	}
	if _, err := h.Tool("manifold_catalog", `{"preset":"go-lib","module":"notes"}`); err == nil {
		t.Error("module and preset together were accepted")
	}
	if builds.Load() != 1 {
		t.Errorf("%d builds, want 1", builds.Load())
	}
}

// A catalog built on an older line than the inventory's is rebuilt when it is next asked for.
func TestCatalogFollowsTheLine(t *testing.T) {
	builds := fakeCatalog(t, nil)
	var surface atomic.Value
	surface.Store("v0.27.3")
	old := newService
	newService = func() *inventory.Service {
		return inventory.NewServiceFunc(func(context.Context) (*inventory.Inventory, error) {
			inv := testInventory()
			inv.Line.Surface = surface.Load().(string)
			return inv, nil
		})
	}
	t.Cleanup(func() { newService = old })
	m := &mod{}
	h := moduletest.Start(t, m)
	idle(t, m)
	h.Do(http.MethodGet, "/catalog", "")
	catalogIdle(t, h, m)
	h.Do(http.MethodGet, "/catalog", "")
	catalogIdle(t, h, m)
	if builds.Load() != 1 {
		t.Fatalf("%d builds on one line", builds.Load())
	}
	surface.Store("v0.28.0")
	h.Do(http.MethodPost, "/refresh", "")
	idle(t, m)
	h.Do(http.MethodGet, "/catalog", "")
	catalogIdle(t, h, m)
	_, body := h.Do(http.MethodGet, "/catalog", "")
	if builds.Load() != 2 || !strings.Contains(body, `"surface":"v0.28.0"`) {
		t.Errorf("after a new release: %d builds, %s", builds.Load(), body[:min(len(body), 200)])
	}
}

func TestCatalogView(t *testing.T) {
	var v *module.View
	for _, x := range (&mod{}).Manifest().Views {
		if x.ID == "manifold.catalog" {
			v = &x
		}
	}
	if v == nil {
		t.Fatal("no manifold.catalog view")
	}
	if v.Title != "Catalog" || v.Icon != "library" || !v.Menu || !v.Bare || v.Multi || v.Render != module.Component("manifold/catalog") {
		t.Errorf("view: %+v", v)
	}
	wc, err := v.Describe(context.Background(), nil, module.Window{})
	if err != nil || wc.Kind != "data" || wc.Ref != "manifold:catalog" {
		t.Errorf("describe: %+v %v", wc, err)
	}
	var tool *module.Tool
	for _, x := range (&mod{}).Manifest().Tools {
		if x.Name == "manifold_catalog" {
			tool = &x
		}
	}
	if tool == nil || tool.Level != module.LevelRead {
		t.Fatalf("tool: %+v", tool)
	}
	var schema map[string]any
	if err := json.Unmarshal(tool.Input, &schema); err != nil {
		t.Errorf("input schema: %v", err)
	}
	if tool.Describe(json.RawMessage(`{"module":"notes"}`)) != "Show the Surface module notes" {
		t.Errorf("describe: %q", tool.Describe(json.RawMessage(`{"module":"notes"}`)))
	}
}
