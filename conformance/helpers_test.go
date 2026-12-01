package conformance

import (
	"context"
	"path/filepath"

	gen "github.com/hollis-labs/surface/generate"

	"github.com/hollis-labs/manifold/inventory"
	"github.com/hollis-labs/manifold/manifest"
)

// generateLegacy writes the app's files as `surface generate` does from surface.yaml.
func generateLegacy(_ string, r *manifest.Result) error {
	return gen.Generate(context.Background(), r.Root, filepath.Dir(r.File), r.App, gen.Options{SkipSubstrate: true})
}

func inventoryInput(repo memRepo) inventory.ShapeInput {
	return inventory.ShapeInput{
		App:   inventory.App{Path: "cmd/desk/manifold.yaml"},
		Paths: repo.Paths(),
		Read:  repo.Read,
	}
}
