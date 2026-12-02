package manifold

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/hollis-labs/surface/module"
	"github.com/hollis-labs/surface/module/moduletest"

	"github.com/hollis-labs/manifold/newapp"
)

// startNewAppTest starts only the preview's hooks, rendering under a directory of the test's.
func startNewAppTest(t *testing.T) (*moduletest.Host, *mod, string) {
	t.Helper()
	tmp := t.TempDir()
	old := newAppEngine
	newAppEngine = func() (*newapp.Engine, error) { return newapp.New(newapp.Options{TempDir: tmp}) }
	t.Cleanup(func() { newAppEngine = old })
	m := &mod{}
	h := moduletest.New(t, m)
	m.startNewApp(h)
	t.Cleanup(m.stopNewApp)
	return h, m, tmp
}

func newAppTool(t *testing.T, m *mod, h module.Host, input string) (any, error) {
	t.Helper()
	for _, tool := range m.newAppTools() {
		if tool.Name == "manifold_new_app_preview" {
			return tool.Run(context.Background(), h, json.RawMessage(input))
		}
	}
	t.Fatal("no manifold_new_app_preview tool")
	return nil, nil
}

func noTempLeft(t *testing.T, dir string) {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("a preview left %v behind", left)
	}
}

func TestNewAppRoutes(t *testing.T) {
	h, _, tmp := startNewAppTest(t)

	code, body := h.Do(http.MethodGet, "/newapp/presets", "")
	var list struct{ Presets []newapp.Preset }
	if code != 200 || json.Unmarshal([]byte(body), &list) != nil || len(list.Presets) == 0 || list.Presets[0].ID != "manifold-desk" || list.Presets[0].Source != "surface" {
		t.Fatalf("GET /newapp/presets: %d %s", code, body)
	}
	byID := map[string]newapp.Preset{}
	for _, preset := range list.Presets {
		byID[preset.ID] = preset
	}
	for _, id := range []string{"manifold-desk", "surface-desk", "surface-app"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing supported preset %s", id)
		}
	}
	if !strings.Contains(body, `"name":"repo_name","type":"string","required":true`) || !strings.Contains(body, `"enum":["desk"]`) {
		t.Errorf("inputs: %s", body)
	}

	code, body = h.Do(http.MethodPost, "/newapp/preview", `{"preset":"surface-desk","source":"surface","inputs":{"repo_name":"demo"}}`)
	var p newapp.Preview
	if code != 200 || json.Unmarshal([]byte(body), &p) != nil {
		t.Fatalf("POST /newapp/preview: %d %s", code, body)
	}
	sy, ok := p.File("cmd/demo/surface.yaml")
	if !ok || !strings.Contains(sy.Content, "app: demo\n") {
		t.Errorf("cmd/demo/surface.yaml: %+v", sy)
	}
	if gm, _ := p.File("go.mod"); !strings.Contains(gm.Content, "require github.com/hollis-labs/surface v0.28.9\n") {
		t.Errorf("go.mod:\n%s", gm.Content)
	}
	if p.Version == "" || p.Version != byID["surface-desk"].Version {
		t.Errorf("version %q, the preset's is %q", p.Version, byID["surface-desk"].Version)
	}
	for _, key := range []string{`"tree_summary":{"files":`, `"warnings":[`, `"errors":[]`, `"next_steps":[`, `"inputs":{`, `"version":"`} {
		if !strings.Contains(body, key) {
			t.Errorf("the answer lacks %s", key)
		}
	}
	code, body = h.Do(http.MethodPost, "/newapp/preview", `{"preset":"manifold-desk","source":"surface","inputs":{"repo_name":"modern"}}`)
	if code != 200 || json.Unmarshal([]byte(body), &p) != nil {
		t.Fatalf("modern preview: %d %s", code, body)
	}
	if _, ok := p.File("cmd/modern/surface.yaml"); ok {
		t.Fatal("modern preview gained legacy wiring")
	}
	if _, ok := p.File("cmd/modern/manifold.yaml"); !ok {
		t.Fatal("modern composition missing")
	}
	keyFiles := map[string]bool{}
	for _, f := range toolResult(&p).KeyFiles {
		keyFiles[f.Path] = true
	}
	if !keyFiles["cmd/modern/manifold.yaml"] || !keyFiles["tools/go.mod"] {
		t.Fatal("agent preview lost composition or isolated tool graph")
	}
	noTempLeft(t, tmp)

	for _, c := range []struct{ body, field string }{
		{`{"preset":"surface-desk","inputs":{}}`, "repo_name"},
		{`{"preset":"surface-desk","inputs":{"repo_name":"demo","kind":"plain"}}`, "kind"},
		{`{"preset":"surface-desk","inputs":{"repo_name":"` + strings.Repeat("a", 41) + `"}}`, "repo_name"},
		{`{"preset":"nope","inputs":{"repo_name":"demo"}}`, "preset"},
		{`{"preset":`, "body"},
	} {
		code, body := h.Do(http.MethodPost, "/newapp/preview", c.body)
		var e struct{ Error, Field string }
		if code != http.StatusBadRequest || json.Unmarshal([]byte(body), &e) != nil || e.Field != c.field || e.Error == "" {
			t.Errorf("%s: %d %s, want 400 on %s", c.body, code, body, c.field)
		}
	}
	if code, _ := h.Do(http.MethodGet, "/newapp/preview", ""); code != http.StatusMethodNotAllowed {
		t.Errorf("GET /newapp/preview: %d", code)
	}
	noTempLeft(t, tmp)
}

func TestNewAppTool(t *testing.T) {
	h, m, tmp := startNewAppTest(t)
	tools := m.newAppTools()
	if len(tools) != 1 || tools[0].Level != module.LevelRead {
		t.Fatalf("tools: %+v", tools)
	}
	var schema map[string]any
	if err := json.Unmarshal(tools[0].Input, &schema); err != nil {
		t.Fatalf("input schema: %v", err)
	}
	if d := tools[0].Describe(json.RawMessage(`{"preset":"surface-desk","inputs":{"repo_name":"demo"}}`)); d != "Preview a new app demo from surface-desk" {
		t.Errorf("describe: %s", d)
	}

	out, err := newAppTool(t, m, h, `{"preset":"surface-desk","inputs":{"repo_name":"demo"}}`)
	if err != nil {
		t.Fatal(err)
	}
	r := out.(NewAppToolResult)
	if r.Preset != "surface-desk" || r.TreeSummary.Files != len(r.Files) || len(r.Files) < 25 || len(r.NextSteps) == 0 {
		t.Errorf("result: %+v", r)
	}
	got := map[string]NewAppToolFile{}
	for _, f := range r.KeyFiles {
		got[f.Path] = f
		if len(f.Content) > 4<<10 {
			t.Errorf("%s: %d bytes of content", f.Path, len(f.Content))
		}
	}
	// Only the key files carry contents: surface.yaml, go.mod and package.json for a desk app
	// (it has no deploy.yaml or .cerberus.yaml).
	if len(got) != 3 || !strings.Contains(got["cmd/demo/surface.yaml"].Content, "app: demo") ||
		!strings.Contains(got["go.mod"].Content, "github.com/hollis-labs/surface v0.28.9") ||
		!strings.Contains(got["package.json"].Content, "@hollis-labs/surface-page") {
		t.Errorf("key files: %+v", r.KeyFiles)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "package main") {
		t.Error("the tool returned the contents of a Go file")
	}

	if _, err := newAppTool(t, m, h, `{"preset":"surface-desk","inputs":{}}`); err == nil || !strings.HasPrefix(err.Error(), "repo_name: ") {
		t.Errorf("missing repo_name: %v", err)
	}
	noTempLeft(t, tmp)
}

// The key files are cut to about 4 KB.
func TestNewAppToolCaps(t *testing.T) {
	long := strings.Repeat("x", 5000)
	r := toolResult(&newapp.Preview{Files: []newapp.File{
		{Path: "go.mod", Size: 5000, Text: true, Content: long},
		{Path: "a/deploy.yaml", Size: 3, Text: true, Content: "a:b"},
		{Path: "main.go", Size: 5000, Text: true, Content: long},
	}})
	if len(r.Files) != 3 || len(r.KeyFiles) != 2 || len(r.KeyFiles[0].Content) != 4<<10 || !r.KeyFiles[0].Truncated || r.KeyFiles[1].Path != "a/deploy.yaml" || r.KeyFiles[1].Truncated {
		t.Errorf("%+v", r.KeyFiles)
	}
}

func TestNewAppView(t *testing.T) {
	views := newAppViews()
	if len(views) != 1 {
		t.Fatalf("views: %+v", views)
	}
	v := views[0]
	if v.ID != "manifold.new" || v.Title != "New app" || v.Icon != "plus-square" || !v.Menu || !v.Bare || v.Render.Entry != "manifold/new" || v.Render.Kind != module.RenderComponent {
		t.Errorf("view: %+v", v)
	}
	wc, err := v.Describe(context.Background(), nil, module.Window{})
	if err != nil || wc.Ref != "manifold:new" {
		t.Errorf("describe: %+v %v", wc, err)
	}
}
