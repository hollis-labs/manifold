package conformance

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/manifest"
)

// memRepo is a repository in memory.
type memRepo map[string]string

func (m memRepo) Paths() []string { return slices.Sorted(maps.Keys(m)) }
func (m memRepo) Read(_ context.Context, p string) ([]byte, error) {
	s, ok := m[p]
	if !ok {
		return nil, errors.New("no file " + p)
	}
	return []byte(s), nil
}

const surfacePkg = "github.com/hollis-labs/surface/modules/"

// testOptions are a small catalog and core set: notes (a store, a kind) and files.
func testOptions() Options {
	core := manifest.CoreSet{Modules: []manifest.CoreModule{{ID: "notes"}, {ID: "files"}}}
	return Options{
		SurfaceVersion: "v0.28.1",
		Core:           &core,
		Modules: []catalog.Module{
			{ID: "notes", Package: surfacePkg + "notes", Views: []catalog.View{{ID: "notes"}, {ID: "notes.note"}}, Store: true, Kinds: []string{"notes.note"}},
			{ID: "files", Package: surfacePkg + "files", Views: []catalog.View{{ID: "files"}}, Store: true, Kinds: []string{"files.file"}},
		},
	}
}

const deskManifold = `app: desk
title: Desk
auth: off
reason: a local tool
home: desk
modules:
  remove: [{id: files, reason: not needed}]
  add: [desk]
menu:
  groups: [{id: work, title: Work, order: 10}]
  items: [{view: desk, group: work, order: 1}]
  pins: [{view: notes, icon: sticky-note, label: Notes}]
dev_only: [surface.gallery]
`

const deskGo = `package desk

import "github.com/hollis-labs/surface/module"

type mod struct{ module.Base }

func (m *mod) Manifest() module.Manifest {
	return module.Manifest{
		ID: "desk", Title: "Desk",
		Views: append([]module.View{{ID: "desk", Title: "Desk"}}, itemViews()...),
		Store: &module.Store{Migrations: migrations, Dir: "migrations"},
	}
}

func itemViews() []module.View { return []module.View{{ID: "desk.item", Title: "Item"}} }
`

const deskDeploy = `schema: fleet-deploy/v1
app: desk
targets:
  - id: linux-desk
    binary: desk
    preflight:
      - {kind: sqlite_backup, db: ~/.local/share/surface/desk/surface.db, dest: "{backup_dir}/surface.db"}
      - {kind: sqlite_backup, db: ~/.local/share/surface/desk/chat.db, dest: "{backup_dir}/chat.db"}
      - {kind: sqlite_backup, db: ~/.local/share/surface/desk/agents/desk/nanite.db, dest: "{backup_dir}/agents-desk-nanite.db"}
      - {kind: sqlite_backup, db: ~/.local/share/surface/desk/modules/notes/notes.db, dest: "{backup_dir}/notes.db"}
      - {kind: sqlite_backup, db: ~/.local/share/surface/desk/modules/desk/desk.db, dest: "{backup_dir}/desk.db"}
`

// goodApp passes every check.
func goodApp() memRepo {
	return memRepo{
		"go.mod":                     "module example.com/desk\n\ngo 1.26.11\n\nrequire github.com/hollis-labs/surface v0.28.1\n",
		"package.json":               `{"dependencies":{"@hollis-labs/surface-page":"0.28.1","@hollis-labs/surface-ui":"0.28.1"}}`,
		"ui.lock.json":               `{"ref":"v0.28.1","items":{}}`,
		"deploy.yaml":                deskDeploy,
		"cmd/desk/manifold.yaml":     deskManifold,
		"modules/desk/desk.go":       deskGo,
		"modules/desk/desk_test.go":  "package desk\n\nthis is not Go",
		"modules/desk/web/index.tsx": "export default {}",
	}
}

func run(t *testing.T, repo memRepo) *Report {
	t.Helper()
	return Check(context.Background(), repo, "cmd/desk/manifold.yaml", testOptions())
}

// results are the report's results for one check, as "severity: message".
func results(r *Report, id string) []string {
	var out []string
	for _, x := range r.Results {
		if x.ID == id {
			out = append(out, x.Severity+": "+x.Message)
		}
	}
	return out
}

// worst is the worst severity of a check's results ("" when it has none).
func worst(r *Report, id string) string {
	w := ""
	for _, x := range r.Results {
		if x.ID != id {
			continue
		}
		switch {
		case x.Severity == Error:
			w = Error
		case x.Severity == Warn && w != Error:
			w = Warn
		case w == "":
			w = OK
		}
	}
	return w
}

func TestGoodApp(t *testing.T) {
	r := run(t, goodApp())
	if r.Status != OK || r.App != "desk" {
		t.Errorf("status %s:\n%s", r.Status, r.Text())
	}
	for _, id := range Checks {
		if id == CheckGenerated {
			if len(r.NotRun) != 1 || r.NotRun[0].ID != CheckGenerated {
				t.Errorf("not run: %+v", r.NotRun)
			}
			continue
		}
		if worst(r, id) != OK {
			t.Errorf("%s: %v", id, results(r, id))
		}
	}
	if got := results(r, CheckDeployStores); len(got) != 1 || !strings.Contains(got[0], "surface.db, chat.db, agents/desk/nanite.db, modules/notes/notes.db, modules/desk/desk.db") ||
		!strings.Contains(got[0], "desk from its manifest (Go source)") {
		t.Errorf("deploy.stores: %v", got)
	}
	s := r.Shape()
	if s.Status != OK || len(s.Findings) != 0 || len(s.Passed) != len(Checks)-1 || len(s.NotRun) != 1 {
		t.Errorf("shape: %+v", s)
	}
}

// Each check passes on goodApp (TestGoodApp) and fails, or warns, on a change of it.
func TestFailingFixtures(t *testing.T) {
	replace := func(file, old, repl string) func(memRepo) {
		return func(m memRepo) {
			if !strings.Contains(m[file], old) {
				panic(file + " has no " + old)
			}
			m[file] = strings.Replace(m[file], old, repl, 1)
		}
	}
	for _, tc := range []struct {
		name   string
		change func(memRepo)
		id     string
		sev    string
		want   string
	}{
		{"surface.yaml only", func(m memRepo) {
			delete(m, "cmd/desk/manifold.yaml")
			m["cmd/desk/surface.yaml"] = "app: desk\nmodules: [notes, desk]\n"
		}, CheckManifestFile, Warn, "move to manifold.yaml"},
		{"unknown key", replace("cmd/desk/manifold.yaml", "home: desk", "home: desk\nhomepage: x"), CheckManifestValid, Error, "field homepage not found"},
		{"bad app id", replace("cmd/desk/manifold.yaml", "app: desk", "app: Desk"), CheckManifestValid, Error, `app "Desk"`},
		{"remove a module not in the set", replace("cmd/desk/manifold.yaml", "{id: files, reason: not needed}", "{id: files, reason: not needed}, {id: ghost, reason: x}"), CheckManifestValid, Error, "ghost is not in the module set"},
		{"remove without a reason", replace("cmd/desk/manifold.yaml", "{id: files, reason: not needed}", "{id: files}"), CheckModulesReasons, Error, "removing files needs a reason"},
		{"core: none without a reason", replace("cmd/desk/manifold.yaml", "  remove: [{id: files, reason: not needed}]\n", "  core: none\n"), CheckModulesReasons, Error, "core: none needs a reason"},
		{"auth off without a reason", replace("cmd/desk/manifold.yaml", "reason: a local tool\n", ""), CheckAuthReason, Error, "auth: off needs a reason"},
		{"a module nobody has", replace("cmd/desk/manifold.yaml", "add: [desk]", "add: [desk, ghost]"), CheckModulesResolve, Error, "module ghost is neither"},
		{"views not literals", replace("modules/desk/desk.go", "Views: append([]module.View{{ID: \"desk\", Title: \"Desk\"}}, itemViews()...)", "Views: views(m)"), CheckViewsKnown, Warn, "module desk: unknown views"},
		{"home names no view", replace("cmd/desk/manifold.yaml", "home: desk", "home: nowhere"), CheckViewsExist, Error, "home: view nowhere does not exist"},
		{"pin names no view", replace("cmd/desk/manifold.yaml", "{view: notes,", "{view: files,"), CheckViewsExist, Error, "menu.pins: view files does not exist"},
		{"dev_only names no view", replace("cmd/desk/manifold.yaml", "surface.gallery", "surface.nothing"), CheckViewsExist, Error, "dev_only: view surface.nothing"},
		{"a view of an unknown module", func(m memRepo) {
			m["modules/desk/desk.go"] = "package desk\n\nfunc (m *mod) Manifest() module.Manifest { return manifest }\n\nimport \"github.com/hollis-labs/surface/module\"\n"
			m["cmd/desk/manifold.yaml"] = strings.Replace(m["cmd/desk/manifold.yaml"], "home: desk", "home: desk.other", 1)
		}, CheckViewsExist, Warn, "not among the known views (the views of desk are unknown)"},
		{"no web entry", func(m memRepo) { delete(m, "modules/desk/web/index.tsx") }, CheckWebEntry, Error, "module desk has views (desk, desk.item) but no modules/desk/web/index.tsx"},
		{"explicit web", replace("cmd/desk/manifold.yaml", "add: [desk]", "add: [{id: desk, web: src/desk.tsx}]"), CheckWebEntry, Warn, "names its page explicitly (web: src/desk.tsx)"},
		{"a range", replace("package.json", `"@hollis-labs/surface-ui":"0.28.1"`, `"@hollis-labs/surface-ui":"^0.28.1"`), CheckPins, Error, `"^0.28.1", a range`},
		{"pins disagree", replace("ui.lock.json", "v0.28.1", "v0.28.0"), CheckPins, Error, "not on one Surface version: v0.28.0 in lock; v0.28.1 in go"},
		{"a pre-release", func(m memRepo) {
			m["go.mod"] = strings.Replace(m["go.mod"], "v0.28.1", "v0.28.2-0.20261201062633-f22681cfc657", 1)
			m["package.json"] = strings.ReplaceAll(m["package.json"], "0.28.1", "0.28.2-0.20261201062633-f22681cfc657")
			m["ui.lock.json"] = strings.Replace(m["ui.lock.json"], "v0.28.1", "v0.28.2-0.20261201062633-f22681cfc657", 1)
		}, CheckPins, Warn, "not a release"},
		{"a store not backed up", replace("deploy.yaml", "      - {kind: sqlite_backup, db: ~/.local/share/surface/desk/modules/desk/desk.db, dest: \"{backup_dir}/desk.db\"}\n", ""), CheckDeployStores, Error, "target linux-desk does not back up modules/desk/desk.db"},
		{"surface.db not backed up", replace("deploy.yaml", "surface/desk/surface.db", "surface/desk/other.db"), CheckDeployStores, Error, "does not back up surface.db"},
		{"the agent's chat.db not backed up", replace("deploy.yaml", "surface/desk/chat.db", "surface/desk/modules/chat/chat.db"), CheckDeployStores, Error, "does not back up chat.db"},
		{"the agent's nanite.db not backed up", replace("deploy.yaml", "agents/desk/nanite.db", "agents/other/nanite.db"), CheckDeployStores, Error, "does not back up agents/desk/nanite.db"},
		{"a store found by the heuristic", func(m memRepo) {
			m["modules/desk/desk.go"] = "package desk\n"
			m["modules/desk/migrations/0001_init.sql"] = "create table x(y);"
			m["deploy.yaml"] = strings.Replace(m["deploy.yaml"], "modules/desk/desk.db", "modules/desk/other.db", 1)
		}, CheckDeployStores, Error, "desk from a heuristic (no readable manifest; a store if modules/desk/migrations/*.sql exists)"},
		{"a core module without kinds", func(m memRepo) {}, CheckKinds, Warn, "core modules without an item kind (Manifest.Kinds) for their single-item views: notes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := goodApp()
			tc.change(repo)
			opts := testOptions()
			if tc.id == CheckKinds {
				opts.Modules[0].Kinds = nil
			}
			path := "cmd/desk/manifold.yaml"
			if _, ok := repo[path]; !ok {
				path = "cmd/desk/surface.yaml"
			}
			r := Check(context.Background(), repo, path, opts)
			got := results(r, tc.id)
			found := false
			for _, g := range got {
				if strings.HasPrefix(g, tc.sev+": ") && strings.Contains(g, tc.want) {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: want a %s with %q, got %q\n%s", tc.id, tc.sev, tc.want, got, r.Text())
			}
			if want := tc.sev; r.Status != want && !(want == Warn && r.Status == Error) {
				t.Errorf("status %s, want %s", r.Status, want)
			}
		})
	}
}

// A manifest that does not parse stops the checks that need it, and says so.
func TestBrokenManifestStops(t *testing.T) {
	repo := goodApp()
	repo["cmd/desk/manifold.yaml"] = "app: [desk\n"
	r := run(t, repo)
	if r.Status != Error || worst(r, CheckManifestValid) != Error {
		t.Errorf("%s", r.Text())
	}
	var notRun []string
	for _, n := range r.NotRun {
		notRun = append(notRun, n.ID)
	}
	if !slices.Contains(notRun, CheckViewsExist) || !slices.Contains(notRun, CheckPins) {
		t.Errorf("not run: %v", notRun)
	}
}

// The views Surface's core registers are SurfaceCoreViews, at the Surface go.mod pins.
func TestSurfaceCoreViews(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/hollis-labs/surface").Output()
	if err != nil || len(out) == 0 {
		t.Skipf("go list: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "core", "internal", "kernel", "builtin.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	start := strings.Index(src, "var coreViews = []module.View{")
	if start < 0 {
		t.Fatal("no coreViews in builtin.go")
	}
	end := strings.Index(src[start:], "\n}\n")
	var got []string
	for _, m := range regexp.MustCompile(`\{ID: "([a-z.]+)"`).FindAllStringSubmatch(src[start:start+end], -1) {
		got = append(got, m[1])
	}
	if !slices.Equal(got, SurfaceCoreViews) {
		t.Errorf("Surface's core views are %v, SurfaceCoreViews says %v", got, SurfaceCoreViews)
	}
}

// writeApp writes a repository to disk.
func writeApp(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, s := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// diskApp is goodApp with core: none (so nothing is looked up in the Go module cache).
func diskApp() memRepo {
	m := goodApp()
	m["cmd/desk/manifold.yaml"] = strings.Replace(m["cmd/desk/manifold.yaml"], "  remove: [{id: files, reason: not needed}]\n", "  core: none\n  reason: a test app\n", 1)
	m["cmd/desk/manifold.yaml"] = strings.Replace(m["cmd/desk/manifold.yaml"], "{view: notes,", "{view: desk.item,", 1)
	m["deploy.yaml"] = strings.Replace(m["deploy.yaml"], "      - {kind: sqlite_backup, db: ~/.local/share/surface/desk/modules/notes/notes.db, dest: \"{backup_dir}/notes.db\"}\n", "", 1)
	return m
}

// generated.current on a checkout: the files `manifold generate` wrote pass; a changed one
// fails. The addendum's done-check: deleting the manifest from a rendered app fails the check.
func TestGeneratedAndMissingManifest(t *testing.T) {
	dir := writeApp(t, diskApp())
	opts := testOptions()
	if _, err := manifest.Generate(context.Background(), filepath.Join(dir, "cmd", "desk", "manifold.yaml"), manifest.Options{Core: opts.Core, SkipSubstrate: true}); err != nil {
		t.Fatal(err)
	}
	opts.SkipSubstrate = true
	r := CheckDir(context.Background(), dir, "", opts)
	if r.Status != OK || worst(r, CheckGenerated) != OK || len(r.NotRun) != 0 {
		t.Fatalf("a rendered app:\n%s", r.Text())
	}

	main := filepath.Join(dir, "cmd", "desk", "main.go")
	raw, _ := os.ReadFile(main)
	if err := os.WriteFile(main, append(raw, "// edited\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	r = CheckDir(context.Background(), dir, "", opts)
	if got := results(r, CheckGenerated); r.Status != Error || len(got) != 1 || !strings.Contains(got[0], "out of date: cmd/desk/main.go. Run `manifold generate`") {
		t.Errorf("a changed generated file: %v\n%s", got, r.Text())
	}
	if err := os.WriteFile(main, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(dir, "cmd", "desk", "manifold.yaml")); err != nil {
		t.Fatal(err)
	}
	r = CheckDir(context.Background(), dir, "", opts)
	if r.Status != Error || worst(r, CheckManifestPresent) != Error {
		t.Errorf("no manifest:\n%s", r.Text())
	}
	r = CheckDir(context.Background(), dir, filepath.Join(dir, "cmd", "desk", "manifold.yaml"), opts)
	if r.Status != Error || worst(r, CheckManifestPresent) != Error {
		t.Errorf("a named manifest that is gone:\n%s", r.Text())
	}
}

// Generated files that say they come from surface.yaml are checked against it, with a warning.
func TestGeneratedFromSurfaceYAML(t *testing.T) {
	files := diskApp()
	files["cmd/desk/surface.yaml"] = "app: desk\ntitle: Desk\nauth: off\nmodules: [desk]\n"
	dir := writeApp(t, files)
	opts := testOptions()
	r, err := manifest.Describe(filepath.Join(dir, "cmd", "desk", "surface.yaml"), manifest.Options{Core: opts.Core})
	if err != nil {
		t.Fatal(err)
	}
	if err := generateLegacy(dir, r); err != nil {
		t.Fatal(err)
	}
	opts.SkipSubstrate = true
	rep := CheckDir(context.Background(), dir, "", opts)
	got := results(rep, CheckGenerated)
	if len(got) != 2 || !strings.HasPrefix(got[0], "warn: the generated files come from surface.yaml (by `surface generate`), not manifold.yaml") ||
		!strings.HasPrefix(got[1], "ok: ") {
		t.Errorf("generated.current: %q", got)
	}
}

// InventoryShape checks the files the inventory read, without generated.current.
func TestInventoryShape(t *testing.T) {
	repo := goodApp()
	repo["ui.lock.json"] = `{"ref":"v0.28.0"}`
	opts := testOptions()
	shape := InventoryShape(opts)
	s := shape(context.Background(), inventoryInput(repo))
	if s.Status != Error || len(s.Findings) != 1 || s.Findings[0].ID != CheckPins || len(s.NotRun) != 1 || s.NotRun[0].Why != InventoryNotRun {
		t.Errorf("shape: %+v", s)
	}
	if slices.Contains(s.Passed, CheckPins) || !slices.Contains(s.Passed, CheckViewsExist) {
		t.Errorf("passed: %v", s.Passed)
	}
}
