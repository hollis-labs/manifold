package scaffolding_test

import (
	"io/fs"
	"testing"

	"github.com/hollis-labs/manifold/scaffolding"
	"github.com/hollis-labs/substrate/folio/service"
)

func TestSurfacePresetDiscovery(t *testing.T) {
	entries, err := fs.ReadDir(scaffolding.Presets, "presets")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	svc := service.New(service.Options{BundledFS: surfaceCatalog(t), UserDir: t.TempDir()})
	got, warnings, listErr := svc.ListPresets()
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(warnings) != 0 {
		t.Fatal(warnings)
	}
	found := map[string]bool{}
	for _, item := range got {
		for _, id := range ids {
			if item.ID == id {
				found[id] = true
				if item.Version == "" || item.Description == "" || item.Author == "" || item.LayerOnly != (id == "surface-ui") {
					t.Fatalf("incomplete preset metadata: %+v", item)
				}
			}
		}
	}
	for _, id := range []string{"surface-app", "surface-desk", "surface-ui", "manifold-desk"} {
		if !found[id] {
			t.Errorf("missing supported preset %s", id)
		}
	}
}
