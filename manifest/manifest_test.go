package manifest

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	gen "github.com/hollis-labs/surface/generate"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// sharedDir is the fixture shared module tree, standing in for Surface's modules on disk.
func sharedDir(t *testing.T) GoModuleDir {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("testdata", "shared"))
	if err != nil {
		t.Fatal(err)
	}
	return func(_, module string) (string, error) {
		if module != "github.com/hollis-labs/surface" {
			t.Errorf("looked up %s", module)
		}
		return dir, nil
	}
}

// golden is what a golden file records: the app as Surface's generator takes it, and the
// warnings.
type golden struct {
	App      gen.App  `json:"app"`
	Warnings []string `json:"warnings"`
}

// TestExpandResolveGolden expands and resolves each fixture app and compares the result with
// testdata/golden/<app>.json (go test ./manifest -run Golden -update rewrites them).
func TestExpandResolveGolden(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("testdata", "repo"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ app, file string }{
		{"desk", FileName}, {"single", FileName}, {"legacy", LegacyFileName}, {"nocapture", FileName},
	} {
		t.Run(c.app, func(t *testing.T) {
			r, err := Describe(filepath.Join(root, "cmd", c.app, c.file), Options{Dir: sharedDir(t)})
			if err != nil {
				t.Fatal(err)
			}
			if r.Root != root {
				t.Errorf("root %s, want %s", r.Root, root)
			}
			g := golden{App: r.App, Warnings: r.Warnings}
			for i, w := range g.Warnings {
				g.Warnings[i] = strings.ReplaceAll(w, root+string(filepath.Separator), "")
			}
			got, err := json.MarshalIndent(g, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			path := filepath.Join("testdata", "golden", c.app+".json")
			if *update {
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s differs (run with -update to see):\n%s", path, got)
			}
		})
	}
}

func TestCoreSet(t *testing.T) {
	c := DefaultCore()
	want := []string{"files", "viewer", "notes", "drafts", "scratch", "diagram", "browser", "terminal", "align", "trackers", "capture"}
	if !reflect.DeepEqual(c.IDs(), want) {
		t.Errorf("core set %v, want %v", c.IDs(), want)
	}
	for _, m := range c.Modules {
		if got, wantAvail := m.IsAvailable(), m.ID != "capture"; got != wantAvail {
			t.Errorf("%s available %v, want %v", m.ID, got, wantAvail)
		}
	}
	if _, err := ParseCore([]byte("modules: [{id: a}, {id: a}]")); err == nil {
		t.Error("a core set listing a module twice parsed")
	}
	if _, err := ParseCore([]byte("modules: [{id: a, later: true}]")); err == nil {
		t.Error("a core set with an unknown key parsed")
	}
}

func mustParse(t *testing.T, y string) *Manifest {
	t.Helper()
	m, err := Parse([]byte(y))
	if err != nil {
		t.Fatalf("parse:\n%s\n%v", y, err)
	}
	return m
}

// TestErrors covers every error case: each manifest must fail to parse, expand or resolve
// with an error containing want.
func TestErrors(t *testing.T) {
	cases := []struct{ name, yaml, want string }{
		// Parse: strictness.
		{"unknown top-level key", "app: a\nmodule: [x]\n", "field module not found"},
		{"unknown key under modules", "app: a\nmodules: {core: default, include: [x]}\n", "field include not found"},
		{"unknown key in an add mapping", "app: a\nmodules: {add: [{id: x, path: y}]}\n", "field path not found"},
		{"unknown key in remove", "app: a\nmodules: {remove: [{id: files, reason: r, why: w}]}\n", "field why not found"},
		{"unknown key in a menu item", "app: a\nmenu: {items: [{view: v, place: 1}]}\n", "field place not found"},
		{"empty file", "", "empty"},
		// Validate: ids and values.
		{"no app", "title: A\n", "app is required"},
		{"bad app id", "app: Acme\n", `app "Acme"`},
		{"bad core value", "app: a\nmodules: {core: some}\n", `modules.core "some"`},
		{"bad auth value", "app: a\nauth: on\n", `auth "on"`},
		{"bad add id", "app: a\nmodules: {add: [Notes]}\n", `module id "Notes"`},
		// Validate: reasons.
		{"auth off without a reason", "app: a\nauth: off\n", "auth: off needs a reason"},
		{"core none without a reason", "app: a\nmodules: {core: none, add: [x]}\n", "core: none needs a reason"},
		{"remove without a reason", "app: a\nmodules: {remove: [{id: files}]}\n", "removing files needs a reason"},
		{"remove twice", "app: a\nmodules: {remove: [{id: files, reason: r}, {id: files, reason: r}]}\n", "files is removed twice"},
		{"a reason with nothing to explain", "app: a\nreason: why\n", "reason explains auth: off"},
		{"a modules reason with the core set", "app: a\nmodules: {reason: why}\n", "modules.reason explains core: none"},
		// Validate: menu and dev_only.
		{"menu group twice", "app: a\nmenu: {groups: [{id: g, title: G, order: 1}, {id: g, title: G, order: 2}]}\n", "g is declared twice"},
		{"menu group without an order", "app: a\nmenu: {groups: [{id: g, title: G}]}\n", "g needs an order"},
		{"menu item twice", "app: a\nmenu: {items: [{view: v}, {view: v}]}\n", "v is placed twice"},
		{"pin without a label", "app: a\nmenu: {pins: [{view: v, icon: i}]}\n", "needs an icon and a label"},
		{"dev_only twice", "app: a\ndev_only: [v, v]\n", "v is listed twice"},
		// Expand.
		{"remove a module not in the core set", "app: a\nmodules: {remove: [{id: ops, reason: r}]}\n", "ops is not in the module set (the core set is"},
		{"remove with core none", "app: a\nmodules: {core: none, reason: r, add: [x], remove: [{id: files, reason: r}]}\n", "files is not in the module set (core: none"},
		{"add a core module", "app: a\nmodules: {add: [notes]}\n", "notes is already in the core set"},
		{"add and remove", "app: a\nmodules: {core: none, reason: r, add: [x, y], remove: [{id: x, reason: r}]}\n", "x is both added and removed"},
		{"add twice differently", "app: a\nmodules: {core: none, reason: r, add: [x, {id: x, import: example.com/x}]}\n", "x is listed twice, with different sources"},
		{"empty set", "app: a\nmodules: {core: none, reason: r}\n", "the module set is empty"},
		{"control: a valid manifest", "app: a\nmodules: {core: default, remove: [{id: files, reason: r}]}\n", ""},
	}
	core := CoreSet{Modules: []CoreModule{{ID: "files"}, {ID: "notes"}}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := Parse([]byte(c.yaml))
			if err == nil {
				_, _, err = Expand(m, core)
			}
			if c.want == "" { // a control: this one is valid
				if err != nil {
					t.Fatalf("a valid manifest failed: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestExpandOrderAndDedup(t *testing.T) {
	core := CoreSet{Modules: []CoreModule{{ID: "b"}, {ID: "a"}, {ID: "later", Available: new(false), Note: "not built"}}}
	m := mustParse(t, "app: x\nmodules: {add: [z, c, z], remove: [{id: a, reason: r}]}\n")
	refs, warnings, err := Expand(m, core)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range refs {
		ids = append(ids, r.ID)
	}
	if want := []string{"b", "z", "c"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("order %v, want %v (core order, then add order)", ids, want)
	}
	want := []string{"core module later is not available yet, so it is skipped (not built)", "modules.add: z is listed twice; it is kept once"}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings %q, want %q", warnings, want)
	}
	// Removing the module that is not available yet is allowed, and silences its warning.
	m = mustParse(t, "app: x\nmodules: {remove: [{id: later, reason: r}]}\n")
	if _, warnings, err = Expand(m, core); err != nil || len(warnings) != 0 {
		t.Errorf("removing an unavailable core module: %v %q", err, warnings)
	}
}

func TestResolveNotFound(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("testdata", "repo"))
	_, err := Resolve([]ModuleRef{{ID: "nowhere"}}, Sources(root, "example.com/acme", sharedDir(t)))
	if err == nil || !strings.Contains(err.Error(), "module nowhere: not found in the app's modules/ or github.com/hollis-labs/surface/modules") {
		t.Errorf("err %v", err)
	}
	// The app's own module path is not looked up as a shared tree.
	if s := SourcesFrom(root, SharedModules[0].Module, nil, SharedModules); len(s) != 1 {
		t.Errorf("an app inside the shared module got %d sources", len(s))
	}
}

func TestSurfaceYAMLFallback(t *testing.T) {
	m, err := ParseSurfaceYAML([]byte("app: old\nauth: off\nmodules: [notes, {id: ext, import: example.com/ext, web: x/web/index.tsx}]\nlog: {level: debug}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Modules.Core != CoreNone || m.Modules.Reason == "" || m.Reason == "" || m.Source != LegacyFileName {
		t.Errorf("mapped header: %+v", m)
	}
	want := []ModuleRef{{ID: "notes"}, {ID: "ext", Import: "example.com/ext", Web: "x/web/index.tsx"}}
	if !reflect.DeepEqual(m.Modules.Add, want) {
		t.Errorf("add %+v, want %+v", m.Modules.Add, want)
	}
	refs, _, err := Expand(m, DefaultCore())
	if err != nil || !reflect.DeepEqual(refs, want) {
		t.Errorf("expanded %+v %v: a surface.yaml takes no core module", refs, err)
	}
	if _, err := ParseSurfaceYAML([]byte("app: old\nmodules: [notes]\nhome: notes\n")); err == nil || !strings.Contains(err.Error(), "field home not found") {
		t.Errorf("surface.yaml with a manifold.yaml key: %v", err)
	}
	// Load warns.
	path := filepath.Join("testdata", "repo", "cmd", "legacy", LegacyFileName)
	if _, warnings, err := Load(path); err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "surface.yaml is deprecated") {
		t.Errorf("Load: %v %q", err, warnings)
	}
}

func TestFindDefault(t *testing.T) {
	root := t.TempDir()
	if _, err := FindDefault(root); err == nil {
		t.Error("found a manifest in an empty directory")
	}
	write := func(rel string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("app: a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("cmd/a/surface.yaml")
	if got, err := FindDefault(root); err != nil || got != filepath.Join(root, "cmd/a/surface.yaml") {
		t.Errorf("surface.yaml alone: %s %v", got, err)
	}
	write("cmd/a/manifold.yaml")
	if got, err := FindDefault(root); err != nil || got != filepath.Join(root, "cmd/a/manifold.yaml") {
		t.Errorf("manifold.yaml is preferred: %s %v", got, err)
	}
	write("cmd/b/manifold.yaml")
	if _, err := FindDefault(root); err == nil || !strings.Contains(err.Error(), "cmd/a/manifold.yaml, cmd/b/manifold.yaml") {
		t.Errorf("two apps: %v", err)
	}
}

// TestGenerateWrites runs the whole path into a scratch copy of the fixture repository: the
// files carry manifold.yaml and `manifold generate` in their headers, and the app metadata.
func TestGenerateWrites(t *testing.T) {
	root := t.TempDir()
	copyTree(t, filepath.Join("testdata", "repo"), root)
	r, err := Generate(t.Context(), filepath.Join(root, "cmd", "desk", FileName), Options{Dir: sharedDir(t), Engine: LinkedEngine, SkipSubstrate: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.App.Modules) != 11 {
		t.Errorf("%d modules", len(r.App.Modules))
	}
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if s := read("cmd/desk/substrate.yaml"); !strings.HasPrefix(s, "# Generated by `manifold generate` from manifold.yaml; DO NOT EDIT.") {
		t.Errorf("substrate.yaml header:\n%s", s)
	}
	wiring := read("cmd/desk/surface_wiring.go")
	for _, want := range []string{"from manifold.yaml", `_ "example.com/acme/modules/notes"`, `_ "github.com/hollis-labs/surface/modules/files"`, `surfaceAuth  = "identity"`} {
		if !strings.Contains(wiring, want) {
			t.Errorf("surface_wiring.go lacks %q:\n%s", want, wiring)
		}
	}
	ts := read("web/src/generated/desk.ts")
	for _, want := range []string{`import m2 from "../../../modules/notes/web/index"`, `import m0 from "@surface/modules/files"`, `"home": "planner"`, `"label": "This week"`, `"surface.gallery"`} {
		if !strings.Contains(ts, want) {
			t.Errorf("desk.ts lacks %q:\n%s", want, ts)
		}
	}
	// An invalid manifest writes nothing.
	bad := filepath.Join(root, "cmd", "bad", FileName)
	if err := os.MkdirAll(filepath.Dir(bad), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("app: bad\nmodules: {add: [notes]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(t.Context(), bad, Options{Dir: sharedDir(t), Engine: LinkedEngine, SkipSubstrate: true}); err == nil {
		t.Error("an invalid manifest generated")
	}
	if _, err := os.Stat(filepath.Join(root, "cmd", "bad", "surface_wiring.go")); !os.IsNotExist(err) {
		t.Errorf("an invalid manifest wrote files: %v", err)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
