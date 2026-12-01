package inventory

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseSurfaceYAML(t *testing.T) {
	m, err := ParseSurfaceYAML(fixture(t, "surface.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if m.App != "desk" || m.Title != "Desk" || m.Addr != "127.0.0.1:8300" || m.Auth != "identity" {
		t.Errorf("header: %+v", m)
	}
	want := []ModuleRef{{ID: "notes"}, {ID: "desk"}, {ID: "files"},
		{ID: "planner", Import: "example.com/me/planner", Web: "../planner/web/index.tsx"}}
	if !reflect.DeepEqual(m.Modules, want) {
		t.Errorf("modules:\n got %+v\nwant %+v", m.Modules, want)
	}
	if _, err := ParseSurfaceYAML(fixture(t, "not-a-manifest.surface.yaml")); !errors.Is(err, ErrNotManifest) {
		t.Errorf("another tool's surface.yaml: err %v, want ErrNotManifest", err)
	}
	if _, err := ParseSurfaceYAML([]byte("app: [unclosed")); err == nil || errors.Is(err, ErrNotManifest) {
		t.Errorf("broken YAML: err %v, want a parse error", err)
	}
}

func TestParseManifoldYAML(t *testing.T) {
	m, err := ParseManifoldYAML([]byte("app: lab\ntitle: Lab\nauth: identity\nmodules: {core: none, reason: one job, add: [lab, {id: x, import: example.com/x}]}\nhome: lab\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := Manifest{App: "lab", Title: "Lab", Auth: "identity", Modules: []ModuleRef{{ID: "lab"}, {ID: "x", Import: "example.com/x"}}}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("got %+v\nwant %+v", m, want)
	}
	if _, err := ParseManifoldYAML([]byte("tool: other\n")); !errors.Is(err, ErrNotManifest) {
		t.Errorf("another tool's manifold.yaml: err %v, want ErrNotManifest", err)
	}
	// An invalid manifest keeps its header, with the error and no modules.
	m, err = ParseManifoldYAML([]byte("app: lab\nmodules: {core: none, add: [lab]}\n"))
	if err == nil || errors.Is(err, ErrNotManifest) || m.App != "lab" || len(m.Modules) != 0 {
		t.Errorf("invalid: %+v %v", m, err)
	}
}

func TestParseGoMod(t *testing.T) {
	g, err := ParseGoMod(fixture(t, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	want := GoPins{Module: "example.com/desk", Surface: "v0.27.1", Substrate: "v0.1.1-0.20261129211305-786189ce2e4c",
		Replaced: []string{"github.com/hollis-labs/libs/core/util"}}
	if !reflect.DeepEqual(g, want) {
		t.Errorf("got %+v\nwant %+v", g, want)
	}
	g, err = ParseGoMod(fixture(t, "go.replaced.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if g.Surface != "v0.27.3" || !reflect.DeepEqual(g.Replaced, []string{surfaceGoModule}) {
		t.Errorf("replace block: %+v", g)
	}
	if _, err := ParseGoMod([]byte("go 1.26\n")); err == nil {
		t.Error("a go.mod without a module directive parsed")
	}
}

func TestParsePackageJSON(t *testing.T) {
	pins, err := ParsePackageJSON("package.json", fixture(t, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []NPMPin{
		{File: "package.json", Package: "@hollis-labs/surface-cards", Spec: "^0.27.1", Version: "0.27.1", Exact: false},
		{File: "package.json", Package: "@hollis-labs/surface-genui", Spec: "workspace:*", Version: "", Exact: false, Dev: true},
		{File: "package.json", Package: "@hollis-labs/surface-page", Spec: "0.27.1", Version: "0.27.1", Exact: true},
		{File: "package.json", Package: "@hollis-labs/surface-ui", Spec: "0.27.1", Version: "0.27.1", Exact: true, Dev: true},
	}
	if !reflect.DeepEqual(pins, want) {
		t.Errorf("got  %+v\nwant %+v", pins, want)
	}
	if _, err := ParsePackageJSON("x/package.json", []byte("{")); err == nil {
		t.Error("broken package.json parsed")
	}
}

func TestNPMSpecVersion(t *testing.T) {
	for spec, want := range map[string]struct {
		v     string
		exact bool
	}{
		"0.27.2":      {"0.27.2", true},
		"v0.27.2":     {"0.27.2", true},
		"=0.27.2":     {"0.27.2", true},
		"^0.27.2":     {"0.27.2", false},
		"~0.27.2":     {"0.27.2", false},
		">=0.27.2":    {"0.27.2", false},
		"0.26.0-rc.1": {"0.26.0-rc.1", true},
		"workspace:*": {"", false},
		"file:../ui":  {"", false},
		"latest":      {"", false},
		"*":           {"", false},
	} {
		v, exact := npmSpecVersion(spec)
		if v != want.v || exact != want.exact {
			t.Errorf("%q: got (%q, %v), want (%q, %v)", spec, v, exact, want.v, want.exact)
		}
	}
}

func TestParseUILock(t *testing.T) {
	l, err := ParseUILock("ui.lock.json", fixture(t, "ui.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	if l.Ref != "v0.27.1" || l.Items != 2 || l.Path != "ui.lock.json" || l.Registry == "" {
		t.Errorf("got %+v", l)
	}
}

func TestParseDeployYAML(t *testing.T) {
	d, err := ParseDeployYAML("deploy.yaml", fixture(t, "deploy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := DeployInfo{Path: "deploy.yaml", Schema: "fleet-deploy/v1", App: "desk", Targets: []string{"linux-desk", "linux-desk-systemd"},
		Binaries: []string{"desk"}, Resources: []string{"desk-svc"}}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("got %+v\nwant %+v", d, want)
	}
}

func TestParseVersionReport(t *testing.T) {
	v, err := ParseVersionReport(fixture(t, "version.json"))
	if err != nil {
		t.Fatal(err)
	}
	if v.AppRevision != "858d8c0c48a6d53c9aeb9004cd530289a47fa50e" || v.AppModified == nil || *v.AppModified ||
		v.SurfaceGoVersion != "v0.27.3" || v.SurfaceWebVersion != "0.27.3" || v.AssetsStatus != "embedded" || len(v.ThemeSHA256) != 64 {
		t.Errorf("got %+v", v)
	}
}

func TestParseInstances(t *testing.T) {
	list, err := ParseInstances(fixture(t, "instances.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Name != "local" || list[2].Name != "127.0.0.1:8302" {
		t.Errorf("list: %+v", list)
	}
	list, err = ParseInstances(fixture(t, "instances.wrapped.yaml"))
	if err != nil || len(list) != 1 || list[0].App != "desk" {
		t.Errorf("wrapped: %+v %v", list, err)
	}
	for _, bad := range []string{"- {app: x}", "- {app: x, url: 'ftp://127.0.0.1'}", "- {app: x, url: 'not a url'}"} {
		if _, err := ParseInstances([]byte(bad)); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if list, found, err := LoadInstances(filepath.Join(t.TempDir(), "missing.yaml")); err != nil || found || list != nil {
		t.Errorf("a missing file: %v %v %v", list, found, err)
	}
}

func TestFindManifests(t *testing.T) {
	got := FindManifests([]string{
		"cmd/app/surface.yaml",
		"surface.yaml",
		"web/node_modules/x/surface.yaml",
		"vendor/x/surface.yaml",
		"inventory/testdata/surface.yaml",
		"scaffolding/presets/surface-desk/files/surface.yaml",
		"examples/demo/surface.yaml",
		"docs/surface.yaml.md",
		"cmd/app/main.go",
		"cmd/moved/manifold.yaml",
		"cmd/moved/surface.yaml",
		"cmd/new/manifold.yaml",
		"web/node_modules/x/manifold.yaml",
		"scaffolding/presets/surface-desk/files/manifold.yaml",
	})
	// manifold.yaml is preferred: a surface.yaml beside one is not listed.
	want := []string{"cmd/app/surface.yaml", "cmd/moved/manifold.yaml", "cmd/new/manifold.yaml", "examples/demo/surface.yaml", "surface.yaml"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNearest(t *testing.T) {
	files := map[string]string{"go.mod": "a", "cmd/app/ui.lock.json": "b", "deploy.yaml": "c"}
	for _, c := range []struct{ dir, name, want string }{
		{"cmd/app", "go.mod", "go.mod"},
		{"cmd/app", "ui.lock.json", "cmd/app/ui.lock.json"},
		{".", "deploy.yaml", "deploy.yaml"},
		{"cmd/app", "package.json", ""},
	} {
		if got := nearest(files, c.dir, c.name); got != c.want {
			t.Errorf("nearest(%q, %q) = %q, want %q", c.dir, c.name, got, c.want)
		}
	}
}

func TestResolveModule(t *testing.T) {
	blobs := map[string]string{"modules/desk/desk.go": "a", "modules/desk/web/index.tsx": "b", "modules/api/api.go": "c"}
	for _, c := range []struct {
		ref  ModuleRef
		want Module
	}{
		{ModuleRef{ID: "desk"}, Module{ID: "desk", Web: "modules/desk/web/index.tsx", Source: "local"}},
		{ModuleRef{ID: "api"}, Module{ID: "api", Source: "local"}},
		{ModuleRef{ID: "notes"}, Module{ID: "notes", Import: "github.com/hollis-labs/surface/modules/notes", Source: "surface"}},
		{ModuleRef{ID: "planner", Import: "example.com/me/planner"}, Module{ID: "planner", Import: "example.com/me/planner", Source: "external"}},
	} {
		if got := resolveModule(blobs, ".", c.ref); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: got %+v, want %+v", c.ref, got, c.want)
		}
	}
}
