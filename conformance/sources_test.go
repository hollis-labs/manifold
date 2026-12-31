package conformance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/manifold/catalog"
)

func TestConformanceUsesAppSelectedCollection(t *testing.T) {
	root, collection := t.TempDir(), t.TempDir()
	put := func(dir, name, body string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(root, "go.mod", "module example.com/app\ngo 1.26\n")
	put(root, "cmd/demo/manifold.yaml", `app: demo
home: shared.home
modules:
 core: none
 reason: collection test
 sources: [{module: example.com/collection, web_prefix: "@collection/modules/", catalog: collection.json}]
 add: [shared]
`)
	put(collection, "collection.json", `{"surface":"v0.28.1","modules":[{"id":"shared","package":"example.com/collection/modules/shared","web":"modules/shared/web/index.tsx","registryItems":["button"]},{"id":"unused","package":"example.com/collection/modules/unused","web":"","registryItems":[]}]}`)
	put(collection, "modules/shared/shared.go", `package shared
import "github.com/hollis-labs/surface/module"
type mod struct {module.Base}
func (*mod) Manifest() module.Manifest {return module.Manifest{ID:"shared", Views:[]module.View{{ID:"shared.home",Title:"Shared"}}}}
`)
	put(collection, "modules/shared/web/index.tsx", "export default {}\n")
	opts := testOptions()
	opts.Dir = root
	// Even a conflicting embedded/tool catalog must not decide this app's module or views.
	opts.Modules = []catalog.Module{{ID: "shared", Package: surfacePkg + "shared", Views: []catalog.View{{ID: "wrong.home"}}}}
	opts.ModuleDir = func(gotRoot, module string) (string, error) {
		if gotRoot != root || module != "example.com/collection" {
			t.Fatalf("wrong source context: %s %s", gotRoot, module)
		}
		return collection, nil
	}
	rep := CheckDir(t.Context(), root, filepath.Join(root, "cmd/demo/manifold.yaml"), opts)
	for _, id := range []string{CheckModulesResolve, CheckViewsKnown, CheckViewsExist} {
		found := false
		for _, r := range rep.Results {
			if r.ID == id {
				found = true
				if r.Severity != OK {
					t.Fatalf("%s: %s", id, r.Message)
				}
			}
		}
		if !found {
			t.Fatalf("missing %s: %s", id, rep.Text())
		}
	}
	// Missing app-pinned catalog must fail, never fall back to the CLI catalog.
	if err := os.Remove(filepath.Join(collection, "collection.json")); err != nil {
		t.Fatal(err)
	}
	rep = CheckDir(t.Context(), root, filepath.Join(root, "cmd/demo/manifold.yaml"), opts)
	for _, r := range rep.Results {
		if r.ID == CheckModulesResolve && r.Severity == Error && strings.Contains(r.Message, "collection.json") {
			return
		}
	}
	t.Fatalf("missing source did not fail: %s", rep.Text())
}

func TestRemoteCollectionCheckDoesNotUseEmbeddedCatalog(t *testing.T) {
	repo := memRepo{
		"go.mod": "module example.com/app\ngo 1.26\n",
		"cmd/demo/manifold.yaml": `app: demo
modules:
 core: none
 reason: test
 sources: [{module: example.com/collection, web_prefix: "@collection/modules/", catalog: collection.json}]
 add: [notes]
`,
	}
	rep := Check(t.Context(), repo, "cmd/demo/manifold.yaml", testOptions())
	for _, r := range rep.Results {
		if r.ID == CheckModulesResolve && r.Severity == Warn && strings.Contains(r.Message, "app checkout") {
			return
		}
	}
	t.Fatalf("remote check claimed knowledge of uninspected source: %s", rep.Text())
}

// Legacy checks must inspect the legacy app's source, not the newer CLI browsing catalog.
func TestImplicitLegacySourceUsesAppCheckout(t *testing.T) {
	root := writeApp(t, memRepo{
		"go.mod":                   "module example.com/legacy\ngo 1.26.11\nrequire github.com/hollis-labs/surface v0.28.1\n",
		"cmd/legacy/manifold.yaml": "app: legacy\nhome: notes.old\nmodules: {core: none, reason: legacy source, add: [notes]}\n",
	})
	sdk := t.TempDir()
	p := filepath.Join(sdk, "modules/notes/notes.go")
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`package notes
import "github.com/hollis-labs/surface/module"
type mod struct{module.Base}
func (*mod) Manifest() module.Manifest {return module.Manifest{ID:"notes",Views:[]module.View{{ID:"notes.old"}}}}
`), 0644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Dir: root, CoreViews: []string{}, ModuleDir: func(_ string, mod string) (string, error) {
		if mod != "github.com/hollis-labs/surface" {
			t.Fatalf("wrong source %s", mod)
		}
		return sdk, nil
	}}
	rep := CheckDir(t.Context(), root, filepath.Join(root, "cmd/legacy/manifold.yaml"), opts)
	if worst(rep, CheckModulesResolve) != OK || worst(rep, CheckViewsExist) != OK {
		t.Fatal(rep.Text())
	}
	opts.ModuleDir = func(string, string) (string, error) { return "", os.ErrNotExist }
	rep = CheckDir(t.Context(), root, filepath.Join(root, "cmd/legacy/manifold.yaml"), opts)
	if worst(rep, CheckModulesResolve) != Error {
		t.Fatal("missing legacy source used a CLI fallback: " + rep.Text())
	}
}

func TestDeployStoresWithoutCatalog(t *testing.T) {
	for _, tc := range []struct {
		name, omit, replacement, status string
	}{
		{"missing local", "modules/desk/desk.db", "other.db", Error},
		{"missing core", "surface.db", "other.db", Error},
		{"module path is not core", "chat.db", "modules/chat/chat.db", Error},
		{"agent path is not core", "chat.db", "agents/bot/chat.db", Error},
		{"known stores covered", "", "", "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := goodApp()
			app["cmd/desk/manifold.yaml"] = strings.Replace(deskManifold, "modules:", `modules:
  sources: [{module: example.com/collection, web_prefix: "@collection/modules/", catalog: collection.json}]`, 1)
			// notes is shared and precedes the local desk module. Its store is unknown.
			deploy := strings.Replace(deskDeploy, "modules/notes/notes.db", "unrelated.db", 1)
			if tc.omit != "" {
				deploy = strings.Replace(deploy, "~/.local/share/surface/desk/"+tc.omit+",", tc.replacement+",", 1)
			}
			app["deploy.yaml"] = deploy
			r := run(t, app)
			shape := r.Shape()
			if shape.Status != tc.status || worst(r, CheckModulesResolve) != Warn {
				t.Fatalf("want %s with unresolved catalog, got %s", tc.status, r.Text())
			}
			for _, n := range shape.NotRun {
				if n.ID == CheckDeployStores {
					t.Fatal("known stores were skipped")
				}
			}
			var incomplete, missing bool
			for _, x := range r.Results {
				if x.ID != CheckDeployStores {
					continue
				}
				switch x.Severity {
				case OK:
					t.Fatal("partial check reported success")
				case Warn:
					incomplete = incomplete || strings.Contains(x.Message, "incomplete")
				case Error:
					if tc.omit == "" || !strings.Contains(x.Message, "does not back up "+tc.omit+" ") {
						t.Fatalf("unexpected store error: %s", x.Message)
					}
					missing = true
				}
			}
			if !incomplete || missing != (tc.omit != "") {
				t.Fatal(r.Text())
			}
		})
	}
}
