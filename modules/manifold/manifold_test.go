package manifold

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"

	"github.com/hollis-labs/manifold/inventory"
)

func testInventory() *inventory.Inventory {
	prs := 2
	at := true
	return &inventory.Inventory{
		GeneratedAt: time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC),
		Line:        inventory.Line{Surface: "v0.27.3", ProxyLatest: "v0.27.2", Substrate: "v0.1.1-0.20261129211305-786189ce2e4c", NPM: map[string]string{"@hollis-labs/surface-page": "0.27.3"}},
		Repos: []inventory.RepoStatus{
			{Repo: "acme/desk", Manifests: 1},
			{Repo: "acme/tools", Ignored: []string{"catalog/surface.yaml: no app: key, so not a Surface app manifest"}},
		},
		Apps: []inventory.App{
			{
				ID: "desk", Key: "acme/desk:cmd/desk/surface.yaml", Kind: inventory.KindApp, Repo: "acme/desk", HeadSHA: "abc",
				Modules: []inventory.Module{{ID: "notes", Source: "surface"}, {ID: "desk", Source: "local"}},
				Go:      &inventory.GoPins{Surface: "v0.27.1", Substrate: "v0.1.1-0.20261129211305-786189ce2e4c"},
				NPM:     []inventory.NPMPin{{Package: "@hollis-labs/surface-page", Spec: "0.27.1", Version: "0.27.1", Exact: true}},
				Lock:    &inventory.LockPin{Ref: "v0.27.1"},
				Deploy:  &inventory.DeployInfo{Targets: []string{"linux-desk"}},
				Drift:   inventory.Drift{Status: inventory.DriftBehind, Version: "v0.27.1", PatchesBehind: 2, ReleasesBehind: 2},
				CI:      &inventory.CIRun{Status: "completed", Conclusion: "success"}, OpenPRs: &prs,
				Instances: []inventory.Instance{{App: "desk", Name: "local", Status: "ok", AtHead: &at,
					Version: &inventory.VersionReport{SurfaceGoVersion: "v0.27.1"}, Matched: true}},
				Shape: &inventory.Shape{Status: inventory.ShapeError, Findings: []inventory.Finding{
					{ID: "pins.exact", Severity: "error", Message: "pins disagree"},
					{ID: "pins.exact", Severity: "error", Message: "a range"},
					{ID: "manifest.file", Severity: "warn", Message: "move to manifold.yaml"},
				}},
			},
			{ID: "demo", Key: "hollis-labs/surface:examples/demo/surface.yaml", Kind: inventory.KindFrameworkExample, Repo: "hollis-labs/surface",
				Drift: inventory.Drift{Status: inventory.DriftUnknown}},
		},
		Instances: []inventory.Instance{
			{App: "nowhere", Name: "x", Status: "unreachable"},
			{App: "stray", Name: "stray", Status: "ok", Source: inventory.SourceCerberus, NoManifest: true, UnmanagedRepo: "acme/stray"},
		},
		Unmanaged: []inventory.Unmanaged{{Repo: "acme/stray", Reasons: []string{"go.mod requires github.com/hollis-labs/surface v0.28.1, and main.go (package main) imports github.com/hollis-labs/surface/app"}}},
	}
}

func start(t *testing.T) (*moduletest.Host, *atomic.Int32, *mod) {
	t.Helper()
	var builds atomic.Int32
	old := newService
	newService = func() *inventory.Service {
		return inventory.NewServiceFunc(func(context.Context) (*inventory.Inventory, error) {
			n := builds.Add(1)
			inv := testInventory()
			inv.GeneratedAt = inv.GeneratedAt.Add(time.Duration(n) * time.Second)
			return inv, nil
		})
	}
	t.Cleanup(func() { newService = old })
	m := &mod{}
	h := moduletest.Start(t, m)
	idle(t, m) // the warm-up build Start begins
	return h, &builds, m
}

func changedTopics(m *mod) int {
	h, ok := m.h.(*moduletest.Host)
	if !ok {
		return 0
	}
	n := 0
	for _, topic := range h.Bus.Topics() {
		if topic == Changed {
			n++
		}
	}
	return n
}

// idle waits until no build runs.
func idle(t *testing.T, m *mod) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		// Idle, and the build's end event published too (it follows the state by a moment):
		// every build publishes a start and an end.
		if _, st := m.svc.Peek(); !st.Refreshing && changedTopics(m)%2 == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a build never finished")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestManifest(t *testing.T) {
	man := (&mod{}).Manifest()
	if man.ID != "manifold" {
		t.Fatalf("id %q", man.ID)
	}
	views := map[string]module.View{}
	for _, v := range man.Views {
		views[v.ID] = v
	}
	if v := views["manifold"]; v.Render.Entry != "manifold/apps" || !v.Menu {
		t.Errorf("apps view: %+v", v)
	}
	if v := views["manifold.app"]; v.Render.Entry != "manifold/app" || !v.Multi {
		t.Errorf("app view: %+v", v)
	}
	for _, tool := range man.Tools {
		if tool.Level != module.LevelRead && !strings.HasPrefix(tool.Name, "manifold_plan") {
			t.Errorf("%s is %s: this slice only reads", tool.Name, tool.Level)
		}
		var schema map[string]any
		if err := json.Unmarshal(tool.Input, &schema); err != nil {
			t.Errorf("%s input schema: %v", tool.Name, err)
		}
	}
	if len(man.Tools) != 6 || len(man.Commands) != 1 || man.Commands[0].ID != "manifold.open" {
		t.Errorf("tools %d commands %+v", len(man.Tools), man.Commands)
	}
}

func TestTools(t *testing.T) {
	h, builds, _ := start(t)
	out, err := h.Tool("manifold_apps", "")
	if err != nil {
		t.Fatal(err)
	}
	s := out.(Summary)
	if len(s.Apps) != 2 || s.Line.Surface != "v0.27.3" || s.Line.ProxyLatest != "v0.27.2" || s.Counts["behind"] != 1 || s.Counts["unknown"] != 0 {
		t.Errorf("summary: %+v", s)
	}
	row := s.Apps[0]
	if row.Go != "v0.27.1" || row.NPM != "0.27.1" || row.Lock != "v0.27.1" || row.Behind != "2 patches (2 releases)" || row.CI != "success" || len(row.Instances) != 1 {
		t.Errorf("row: %+v", row)
	}
	if len(s.Unmatched) != 2 || len(s.Ignored) != 1 || !s.Unmatched[1].NoManifest || s.Unmatched[1].UnmanagedRepo != "acme/stray" || s.Unmatched[1].Source != "cerberus" {
		t.Errorf("unmatched %+v ignored %+v", s.Unmatched, s.Ignored)
	}
	if row.Shape != "error" || strings.Join(row.ShapeFindings, ",") != "error pins.exact,warn manifest.file" || s.ShapeCounts["error"] != 1 || s.Apps[1].Shape != "" {
		t.Errorf("shape: %+v %v", row, s.ShapeCounts)
	}
	if len(s.Unmanaged) != 1 || s.Unmanaged[0].Repo != "acme/stray" || !strings.Contains(s.Unmanaged[0].Reasons[0], "surface/app") {
		t.Errorf("unmanaged: %+v", s.Unmanaged)
	}
	if _, err := h.Tool("manifold_apps", `{"refresh":false}`); err != nil || builds.Load() != 1 {
		t.Errorf("the cache was not used: %d builds, %v", builds.Load(), err)
	}
	if _, err := h.Tool("manifold_apps", `{"refresh":true}`); err != nil || builds.Load() != 2 {
		t.Errorf("refresh: %d builds, %v", builds.Load(), err)
	}
	// A start and an end for the warm-up build and for the refresh.
	if got := h.Bus.Topics(); len(got) != 4 || got[0] != Changed || got[3] != Changed {
		t.Errorf("events: %v", got)
	}

	for _, ref := range []string{"desk", "acme/desk", "desk", "acme/desk:cmd/desk/surface.yaml"} {
		out, err := h.Tool("manifold_app", `{"app":"`+ref+`"}`)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if d := out.(AppDetail); d.App.ID != "desk" || d.Line.Surface != "v0.27.3" {
			t.Errorf("%s: %+v", ref, d)
		}
	}
	if _, err := h.Tool("manifold_app", `{"app":"nothing"}`); err == nil || !strings.Contains(err.Error(), "no Manifold app") {
		t.Errorf("unknown app: %v", err)
	}
	if _, err := h.Tool("manifold_app", `{}`); err == nil {
		t.Error("an empty app was accepted")
	}
}

func TestRoutes(t *testing.T) {
	h, builds, m := start(t)
	code, body := h.Do(http.MethodGet, "/apps", "")
	var snap Snapshot
	if code != 200 || json.Unmarshal([]byte(body), &snap) != nil || snap.Inventory == nil || len(snap.Inventory.Apps) != 2 ||
		snap.State.Stale || snap.State.Refreshing || snap.State.BuiltAt.IsZero() {
		t.Fatalf("GET /apps: %d %s", code, body)
	}
	if code, body := h.Do(http.MethodGet, "/app?ref=acme/desk", ""); code != 200 || !strings.Contains(body, `"id":"desk"`) || !strings.Contains(body, `"state":`) {
		t.Errorf("GET /app: %d %s", code, body)
	}
	if code, _ := h.Do(http.MethodGet, "/app?ref=nothing", ""); code != 404 {
		t.Errorf("GET /app unknown: %d", code)
	}
	if code, _ := h.Do(http.MethodGet, "/app", ""); code != 400 {
		t.Errorf("GET /app without ref: %d", code)
	}
	if builds.Load() != 1 {
		t.Errorf("a fresh cache was rebuilt: %d builds", builds.Load())
	}
	if code, body := h.Do(http.MethodPost, "/refresh", ""); code != http.StatusAccepted || !strings.Contains(body, `"refreshing":true`) {
		t.Errorf("POST /refresh: %d %s", code, body)
	}
	idle(t, m)
	if builds.Load() != 2 {
		t.Errorf("POST /refresh: %d builds", builds.Load())
	}
	if got := h.Bus.Topics(); len(got) != 4 || got[3] != Changed {
		t.Errorf("events: %v", got)
	}
	if code, _ := h.Do(http.MethodPost, "/apps", ""); code != http.StatusMethodNotAllowed {
		t.Errorf("POST /apps: %d", code)
	}
}

// A view never waits for a build: a stored inventory answers while the first build hangs,
// and a stale one starts a rebuild in the background.
func TestRoutesNeverWait(t *testing.T) {
	release := make(chan struct{})
	var builds atomic.Int32
	old := newService
	newService = func() *inventory.Service {
		return inventory.NewServiceFunc(func(ctx context.Context) (*inventory.Inventory, error) {
			builds.Add(1)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return testInventory(), nil
		})
	}
	t.Cleanup(func() { newService = old })

	stored := testInventory()
	stored.GeneratedAt = time.Now().Add(-time.Hour)
	b, _ := json.Marshal(stored)
	m := &mod{}
	h := moduletest.New(t, m)
	if err := os.WriteFile(filepath.Join(h.DataDir(), StoreFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	defer close(release)

	done := make(chan struct{})
	var code int
	var body string
	go func() { code, body = h.Do(http.MethodGet, "/apps", ""); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("GET /apps waited for the build")
	}
	var snap Snapshot
	if code != 200 || json.Unmarshal([]byte(body), &snap) != nil || snap.Inventory == nil ||
		!snap.Inventory.GeneratedAt.Equal(stored.GeneratedAt) || !snap.State.Stale || !snap.State.Refreshing {
		t.Fatalf("GET /apps: %d %s", code, body)
	}
	if out, err := h.Tool("manifold_apps", ""); err != nil || out.(Summary).GeneratedAt.Equal(time.Time{}) {
		t.Errorf("the tool waited or failed on a stale cache: %v", err)
	}
	for i := 0; i < 500 && builds.Load() == 0; i++ { // the warm-up's goroutine may not have begun
		time.Sleep(time.Millisecond)
	}
	if builds.Load() != 1 {
		t.Errorf("%d builds started, want the one warm-up", builds.Load())
	}
}

func TestOpenCommand(t *testing.T) {
	h, _, _ := start(t)
	out, err := h.RunCommand(context.Background(), "manifold.open", nil)
	if err != nil {
		t.Fatal(err)
	}
	if w := out.(module.Window); w.View != "manifold" {
		t.Errorf("open: %+v", w)
	}
	out, err = h.RunCommand(context.Background(), "manifold.open", map[string]any{"app": "basalisk"})
	if err != nil {
		t.Fatal(err)
	}
	if w := out.(module.Window); w.View != "manifold.app" || w.Key != "basalisk" || w.Args["app"] != "basalisk" {
		t.Errorf("open app: %+v", w)
	}
	man := (&mod{}).Manifest()
	for _, v := range man.Views {
		if v.ID == "manifold.catalog" || v.ID == "manifold.new" {
			continue // the catalog and a new app are not an existing app's
		}
		wc, err := v.Describe(context.Background(), h, module.Window{Args: map[string]any{"app": "basalisk"}})
		if err != nil || wc.Ref != "manifold:basalisk" {
			t.Errorf("%s describe: %+v %v", v.ID, wc, err)
		}
	}
}

func TestCallerCancelDoesNotCancelBuild(t *testing.T) {
	var sawCanceled atomic.Bool
	old := newService
	newService = func() *inventory.Service {
		return inventory.NewServiceFunc(func(ctx context.Context) (*inventory.Inventory, error) {
			sawCanceled.Store(ctx.Err() != nil)
			return testInventory(), nil
		})
	}
	t.Cleanup(func() { newService = old })
	m := &mod{}
	moduletest.Start(t, m)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.get(ctx, false); err != nil {
		t.Fatal(err)
	}
	if sawCanceled.Load() {
		t.Error("the build ran on the caller's canceled context")
	}
}
