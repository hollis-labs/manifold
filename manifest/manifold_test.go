package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestManifoldItself checks cmd/manifold/manifold.yaml describes the same app as
// cmd/manifold/surface.yaml beside it, and that generating from it writes the files committed
// today (generated from surface.yaml) apart from the header lines and the app metadata.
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
	fromSurface, err := Describe(filepath.Join(app, LegacyFileName), Options{Dir: noShared})
	if err != nil {
		t.Fatal(err)
	}
	if len(fromManifold.Warnings) != 0 {
		t.Errorf("warnings: %q", fromManifold.Warnings)
	}
	a, b := fromManifold.App, fromSurface.App
	if a.Name != b.Name || a.Title != b.Title || a.Addr != b.Addr || a.Auth != b.Auth || !reflect.DeepEqual(a.Modules, b.Modules) {
		t.Errorf("manifold.yaml describes %+v\nsurface.yaml describes %+v", a, b)
	}
	if a.Home != "manifold" || b.Home != "" {
		t.Errorf("home: %q from manifold.yaml, %q from surface.yaml", a.Home, b.Home)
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
	if _, err := Generate(t.Context(), filepath.Join(root, "cmd", "manifold", FileName), Options{Dir: noShared, SkipSubstrate: true}); err != nil {
		t.Fatal(err)
	}
	// What generating from manifold.yaml changes in the committed files: the source file's name
	// and command in the headers, and the home view in the metadata.
	normalize := strings.NewReplacer(
		"from manifold.yaml", "from surface.yaml",
		"the modules manifold.yaml lists", "the modules surface.yaml lists",
		"`manifold generate`", "`surface generate`",
		`"home": "manifold"`, `"home": null`,
	)
	for _, f := range []string{
		"cmd/manifold/substrate.yaml", "cmd/manifold/surface_wiring.go", "cmd/manifold/main.go",
		"cmd/manifold/webui/embed.go", "web/src/generated/manifold.ts",
	} {
		got, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(repo, f))
		if err != nil {
			t.Fatal(err)
		}
		if normalize.Replace(string(got)) != string(want) {
			t.Errorf("%s differs beyond the header and meta:\n--- generated from manifold.yaml\n%s\n--- committed\n%s", f, got, want)
		}
	}
}
