package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestManifoldItself exercises the app's explicit core:none composition through generation.
func TestManifoldItself(t *testing.T) {
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(repo, "cmd", "manifold")
	noShared := func(string, string) (string, error) {
		t.Error("Manifold's own app looked up a shared module tree")
		return "", os.ErrNotExist
	}
	fromManifold, err := Describe(filepath.Join(app, FileName), Options{Dir: noShared})
	if err != nil {
		t.Fatal(err)
	}
	a := fromManifold.App
	if a.Name != "manifold" || a.Home != "manifold" || a.Auth != "identity" || len(a.Modules) != 1 || a.Modules[0].Import != "github.com/hollis-labs/manifold/modules/manifold" {
		t.Fatalf("self composition: %+v", a)
	}

	// Generate into a scratch repository holding just what the generator reads.
	root := t.TempDir()
	for _, f := range []string{"go.mod", "cmd/manifold/manifold.yaml", "modules/manifold/web/index.tsx"} {
		raw, err := os.ReadFile(filepath.Join(repo, f))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Generate(t.Context(), filepath.Join(root, "cmd", "manifold", FileName), Options{Dir: noShared, Engine: LinkedEngine, SkipSubstrate: true}); err != nil {
		t.Fatal(err)
	}
	goSource, err := os.ReadFile(filepath.Join(root, "cmd/manifold/surface_wiring.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(goSource), `"github.com/hollis-labs/manifold/modules/manifold"`) {
		t.Fatal("app module was not wired")
	}
	web, err := os.ReadFile(filepath.Join(root, "web/src/generated/manifold.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`../../../modules/manifold/web/index`, `"home": "manifold"`} {
		if !strings.Contains(string(web), want) {
			t.Fatalf("web composition missing %s", want)
		}
	}
}
