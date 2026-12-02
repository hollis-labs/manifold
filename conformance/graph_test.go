package conformance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectionSDKMinimumCannotSilentlyRepairAppPins(t *testing.T) {
	// Synthetic local graph: collection requires a higher SDK than the app's direct pin.
	// Real SDK generation/build compatibility is covered by the opt-in integration proof.
	root := writeApp(t, memRepo{
		"old/go.mod":        "module github.com/hollis-labs/surface\ngo 1.26.11\n",
		"new/go.mod":        "module github.com/hollis-labs/surface\ngo 1.26.11\n",
		"collection/go.mod": "module example.com/collection\ngo 1.26.11\nrequire github.com/hollis-labs/surface v0.28.9\n",
		"app/go.mod": `module example.com/app
go 1.26.11
require (
 github.com/hollis-labs/surface v0.28.1
 example.com/collection v0.1.0
)
replace github.com/hollis-labs/surface v0.28.1 => ../old
replace github.com/hollis-labs/surface v0.28.9 => ../new
replace example.com/collection => ../collection
`,
		"app/go.sum": "",
		"app/cmd/demo/manifold.yaml": `app: demo
modules:
 core: none
 reason: test collection
 sources: [{module: example.com/collection, web_prefix: "@collection/", catalog: collection.json}]
 add: [notes]
`,
	})
	app := filepath.Join(root, "app")
	before, err := os.ReadFile(filepath.Join(app, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "-mod=mod")
	rep := CheckDir(t.Context(), app, filepath.Join(app, "cmd/demo/manifold.yaml"), Options{Dir: app})
	if worst(rep, CheckModulesResolve) != Error || !strings.Contains(rep.Text(), "effective Go graph read-only") {
		t.Fatalf("did not fail clearly: %s", rep.Text())
	}
	after, _ := os.ReadFile(filepath.Join(app, "go.mod"))
	sum, _ := os.ReadFile(filepath.Join(app, "go.sum"))
	if string(after) != string(before) || len(sum) != 0 {
		t.Fatal("conformance changed app dependency files")
	}
}
