// Package catalog describes reusable modules and app presets. Module metadata is enriched
// from the published collection selected by this producer checkout. The embedded snapshot
// is for catalog browsing, never authority for another app's generation or conformance.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/hollis-labs/manifold/internal/modulecatalog"
	"github.com/hollis-labs/manifold/inventory"
)

// The collection's generated envelope supplies package discovery; catalogen enriches it
// with Go manifests. The legacy SurfaceModules API and JSON key remain wire-compatible.
//
//go:generate go run ../internal/catalogen/importsgen -o ../internal/catalogen/imports_gen.go
//go:generate go run ../internal/catalogen -o collection_modules.json
//go:embed collection_modules.json
var surfaceModulesJSON []byte

// Catalog is GET /catalog's catalog.
type Catalog struct {
	GeneratedAt    time.Time      `json:"generated_at"`
	Line           inventory.Line `json:"line"`
	SurfaceModules []Module       `json:"surface_modules"`
	Presets        []Preset       `json:"presets"`
	Errors         []string       `json:"errors,omitempty"`
}

// Module is the shared catalog declaration.
type Module = modulecatalog.Module

// View is the shared catalog declaration.
type View = modulecatalog.View

// Command is the shared catalog declaration.
type Command = modulecatalog.Command

// Tool is the shared catalog declaration.
type Tool = modulecatalog.Tool

// Setting is the shared catalog declaration.
type Setting = modulecatalog.Setting

// Preset sources.
const (
	SourceSurface = "surface"
	SourceFolio   = "folio"
)

// Preset is one preset an app can be scaffolded from.
type Preset struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Description string `json:"description"`
	// Source is SourceSurface (Surface's preset pack) or SourceFolio (Folio's bundled presets).
	Source string `json:"source"`
	// Repo is owner/name, Path the preset's directory in it and Ref what it was read at (the
	// Surface tag, or the Substrate commit).
	Repo      string   `json:"repo"`
	Path      string   `json:"path"`
	Ref       string   `json:"ref"`
	LayerOnly bool     `json:"layer_only"`
	Composes  []string `json:"composes"`
	Inputs    []Input  `json:"inputs"`
}

// Input is one of a preset's inputs.
type Input struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

// ModulesFile is the generated collection envelope.
type ModulesFile = modulecatalog.ModulesFile

var embedded = sync.OnceValues(func() (ModulesFile, error) {
	var f ModulesFile
	if err := json.Unmarshal(surfaceModulesJSON, &f); err != nil {
		return ModulesFile{}, fmt.Errorf("collection_modules.json: %w", err)
	}
	return f, nil
})

// SurfaceModulesJSON is the embedded file as generated.
func SurfaceModulesJSON() []byte { return append([]byte(nil), surfaceModulesJSON...) }

// SurfaceModules returns the embedded collection snapshot and its producer SDK version.
// The legacy name is retained for API compatibility. The slice is shared: do not change it.
func SurfaceModules() ([]Module, string, error) {
	f, err := embedded()
	return f.Modules, f.Surface, err
}

// FindModule finds a module in the browsing snapshot, not an app-selected source.
func FindModule(id string) (Module, bool) {
	mods, _, _ := SurfaceModules()
	for _, m := range mods {
		if m.ID == id {
			return m, true
		}
	}
	return Module{}, false
}

// FindPresets are the presets with this id, from source when it is set.
func (c *Catalog) FindPresets(id, source string) []Preset {
	var out []Preset
	for _, p := range c.Presets {
		if p.ID == id && (source == "" || p.Source == source) {
			out = append(out, p)
		}
	}
	return out
}
