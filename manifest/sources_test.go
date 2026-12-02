package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func putSourceFile(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionResolutionAndRegistryRequirements(t *testing.T) {
	root, collection := t.TempDir(), t.TempDir()
	putSourceFile(t, root, "go.mod", "module example.com/app\n\ngo 1.26\n")
	putSourceFile(t, root, "modules/owned/owned.go", "package owned\n")
	putSourceFile(t, root, "modules/owned/web/index.tsx", "export default {}\n")
	// The collection has an owned module too: the app must win, including registry requirements.
	putSourceFile(t, collection, "collection.json", `{"surface":"v0.28.1","modules":[
 {"id":"owned","package":"example.com/collection/modules/owned","web":"modules/owned/web/index.tsx","registryItems":["unselected"]},
 {"id":"shared","package":"example.com/collection/modules/shared","web":"modules/shared/web/index.tsx","registryItems":["button","card"]},
 {"id":"backend","package":"example.com/collection/modules/backend","web":"","registryItems":[]},
 {"id":"unused","package":"example.com/collection/modules/unused","web":"modules/unused/web/index.tsx","registryItems":["unused"]}]}`)
	putSourceFile(t, root, "cmd/demo/manifold.yaml", `app: demo
modules:
 core: none
 reason: a focused test
 sources:
  - module: example.com/collection
    web_prefix: "@collection/modules/"
    catalog: collection.json
 add: [owned, shared, backend]
`)
	putSourceFile(t, collection, "modules/shared/shared.go", "package shared\n")
	putSourceFile(t, collection, "modules/shared/web/index.tsx", "export default {}\n")
	putSourceFile(t, collection, "modules/backend/backend.go", "package backend\n")
	calls := 0
	opts := Options{Engine: LinkedEngine, SkipSubstrate: true, Dir: func(gotRoot, module string) (string, error) {
		calls++
		if gotRoot != root || module != "example.com/collection" {
			t.Fatalf("resolved in wrong graph: %s %s", gotRoot, module)
		}
		return collection, nil
	}}
	r, err := Generate(t.Context(), filepath.Join(root, "cmd/demo/manifold.yaml"), opts)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("source not cached: %d calls", calls)
	}
	if m := r.App.Modules; m[0].Import != "example.com/app/modules/owned" || m[1].Web != "@collection/modules/shared" || m[2].Web != "" {
		t.Fatalf("wrong selection: %+v", m)
	}
	if !reflect.DeepEqual(r.Sources.RegistryItems, []string{"button", "card"}) {
		t.Fatalf("wrong module requirements: %v", r.Sources.RegistryItems)
	}
	raw, err := os.ReadFile(filepath.Join(root, "web/src/generated/demo.sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), root) || strings.Contains(string(raw), collection) {
		t.Fatal("source declaration leaks machine paths")
	}
	var decl SourceDeclaration
	if err := json.Unmarshal(raw, &decl); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decl, r.Sources) {
		t.Fatal("source declaration did not round trip")
	}
	page := "node_modules/@hollis-labs/surface-page/"
	putSourceFile(t, root, page+"package.json", `{"version":"0.28.1","surface":{"registryItems":"dist/required.json"}}`)
	putSourceFile(t, root, page+"dist/required.json", `["dialog","button"]`)
	items, err := decl.RequiredRegistryItems(root)
	if err != nil || !reflect.DeepEqual(items, []string{"button", "card", "dialog"}) {
		t.Fatalf("app page + collection union: %v %v", items, err)
	}
	// Changing only the app's installed page metadata must affect installation.
	putSourceFile(t, root, page+"dist/required.json", `["popover"]`)
	items, err = decl.RequiredRegistryItems(root)
	if err != nil || !reflect.DeepEqual(items, []string{"button", "card", "popover"}) {
		t.Fatalf("stale page metadata: %v %v", items, err)
	}
	// An explicit import from the collection still contributes its registry requirements.
	putSourceFile(t, root, "cmd/demo/manifold.yaml", `app: demo
modules:
 core: none
 reason: test
 sources: [{module: example.com/collection, web_prefix: "@collection/modules/", catalog: collection.json}]
 add: [{id: shared, import: example.com/collection/modules/shared, web: "@collection/modules/shared"}]
`)
	r, err = Describe(filepath.Join(root, "cmd/demo/manifold.yaml"), opts)
	if err != nil || !reflect.DeepEqual(r.Sources.RegistryItems, []string{"button", "card"}) {
		t.Fatalf("explicit import requirements: %+v %v", r, err)
	}
}

func TestDeclaredCollectionIsAuthoritative(t *testing.T) {
	dir := t.TempDir()
	tree := SharedTree{Module: "example.com/collection", WebPrefix: "@collection/modules/", Catalog: "collection.json"}
	putSourceFile(t, dir, "modules/notes/notes.go", "package notes\n")
	putSourceFile(t, dir, "collection.json", `{"surface":"v0.28.1","modules":[]}`)
	s := &SharedSource{Tree: tree, Root: t.TempDir(), Dir: func(string, string) (string, error) { return dir, nil }}
	if _, ok, err := s.Lookup("notes"); err != nil || ok {
		t.Fatalf("unlisted disk module accepted: %v %v", ok, err)
	}
	for _, body := range []string{
		`{`,
		`{"modules":[{"id":"notes","package":"example.com/other/modules/notes"}]}`,
		`{"modules":[{"id":"notes","package":"example.com/collection/modules/notes","web":"../escape.tsx"}]}`,
		`{"modules":[{"id":"notes","package":"example.com/collection/modules/notes","registryItems":["--all"]}]}`,
		`{"modules":[{"id":"notes","package":"example.com/collection/modules/notes"},{"id":"notes","package":"example.com/collection/modules/notes"}]}`,
	} {
		putSourceFile(t, dir, "collection.json", body)
		if _, err := LoadCollection(dir, tree); err == nil {
			t.Fatalf("accepted bad catalog %s", body)
		}
	}
	if err := os.Remove(filepath.Join(dir, "collection.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCollection(dir, tree); err == nil {
		t.Fatal("missing catalog silently accepted")
	}
}

func TestExplicitEmptySourcesAndValidation(t *testing.T) {
	root := t.TempDir()
	putSourceFile(t, root, "go.mod", "module example.com/app\n")
	putSourceFile(t, root, "cmd/demo/manifold.yaml", "app: demo\nmodules: {core: none, reason: test, sources: [], add: [notes]}\n")
	_, err := Describe(filepath.Join(root, "cmd/demo/manifold.yaml"), Options{Dir: func(string, string) (string, error) {
		t.Fatal("explicit empty sources used a legacy fallback")
		return "", nil
	}})
	if err == nil {
		t.Fatal("unresolved module accepted")
	}
	for _, sources := range []string{
		`[{module: example.com/collection, web_prefix: "@collection/", catalog: ../outside.json}]`,
		`[{module: example.com/collection, web_prefix: collection}]`,
		`[{module: example.com/collection, web_prefix: "@collection/", typo: true}]`,
		`[{module: example.com/collection, web_prefix: "@collection/"}, {module: example.com/other, web_prefix: "@collection/"}]`,
	} {
		if _, err := Parse([]byte("app: demo\nmodules:\n sources: " + sources + "\n")); err == nil {
			t.Fatalf("bad sources accepted: %s", sources)
		}
	}
}

// Defaults follow the app's deliberate source era; modern missing collections fail closed.
func TestDefaultDiscoveryFollowsAppSource(t *testing.T) {
	for _, pin := range []string{"v0.28.1", "v0.29.0"} {
		t.Run(pin, func(t *testing.T) {
			root, shared := t.TempDir(), t.TempDir()
			putSourceFile(t, root, "go.mod", "module example.com/app\n\ngo 1.26.11\nrequire github.com/hollis-labs/surface "+pin+"\n")
			putSourceFile(t, root, "cmd/app/manifold.yaml", "app: app\nmodules: {core: none, reason: focused app, add: [notes]}\n")
			putSourceFile(t, shared, "modules/notes/notes.go", "package notes\n")
			putSourceFile(t, shared, "modules/notes/web/index.tsx", "export default {}\n")
			missing := false
			dir := func(_ string, mod string) (string, error) {
				want := "github.com/hollis-labs/surface"
				if pin == "v0.29.0" {
					want = Collection.Module
				}
				if mod != want {
					t.Fatalf("source lookup %s, want %s", mod, want)
				}
				if missing {
					return "", os.ErrNotExist
				}
				return shared, nil
			}
			if pin == "v0.29.0" {
				putSourceFile(t, shared, "collection.json", `{"surface":"v0.29.0","modules":[{"id":"notes","package":"github.com/hollis-labs/manifold-modules/modules/notes","web":"modules/notes/web/index.tsx","registryItems":["text"]}]}`)
			}
			r, err := Describe(filepath.Join(root, "cmd/app/manifold.yaml"), Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			want := "github.com/hollis-labs/surface/modules/notes"
			if pin == "v0.29.0" {
				want = Collection.Module + "/modules/notes"
			}
			if r.App.Modules[0].Import != want {
				t.Fatalf("resolved %s", r.App.Modules[0].Import)
			}
			missing = true
			if _, err := Describe(filepath.Join(root, "cmd/app/manifold.yaml"), Options{Dir: dir}); err == nil {
				t.Fatal("missing app source fell back")
			}
		})
	}
}
