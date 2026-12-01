// Package catalog is what can go into a Manifold app: every Surface module with its views,
// commands, tools and settings, the presets an app can be scaffolded from, and the current
// version line. It only reads.
//
// The Surface modules are generated at build time from the Surface release go.mod pins
// (internal/catalogen) and embedded here; the presets are read over the GitHub API at the
// line's Surface tag and Substrate commit.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

// The Surface modules, from the Surface release go.mod pins. catalogen writes the file in two
// steps: the list of module packages to import (from `go list`), then the manifests they
// register. TestGeneratedIsCurrent in internal/catalogen fails when it is out of date.
//
//go:generate go run ../internal/catalogen/importsgen -o ../internal/catalogen/imports_gen.go
//go:generate go run ../internal/catalogen -o surface_modules.json
//go:embed surface_modules.json
var surfaceModulesJSON []byte

// Catalog is GET /catalog's catalog.
type Catalog struct {
	GeneratedAt    time.Time      `json:"generated_at"`
	Line           inventory.Line `json:"line"`
	SurfaceModules []Module       `json:"surface_modules"`
	Presets        []Preset       `json:"presets"`
	Errors         []string       `json:"errors,omitempty"`
}

// Module is one Surface module: what its manifest registers.
type Module struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	About string `json:"about,omitempty"`
	// Package is the Go import path that registers it.
	Package  string    `json:"package"`
	Views    []View    `json:"views"`
	Commands []Command `json:"commands"`
	Tools    []Tool    `json:"tools"`
	Settings []Setting `json:"settings"`
	// Store says the module declares a local store: <data>/modules/<id>/<id>.db.
	Store bool `json:"store,omitempty"`
	// Kinds are the item kinds the module declares (Manifest.Kinds), for its single-item views
	// and /o/<kind>/<id> links. Empty while the Surface pinned has no Manifest.Kinds.
	Kinds []string `json:"kinds,omitempty"`
}

// View is a module's view.
type View struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Menu  bool   `json:"menu,omitempty"`
	Multi bool   `json:"multi,omitempty"`
}

// Command is a module's command.
type Command struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Tool is a module's agent tool. Level is the one in force: Surface treats an empty or
// unknown level as "write".
type Tool struct {
	Name        string `json:"name"`
	Level       string `json:"level"`
	Description string `json:"description"`
}

// Setting is a module's live setting.
type Setting struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
}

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

// ModulesFile is the generated file's shape: the Surface version the modules were read from
// and the modules, sorted by id.
type ModulesFile struct {
	Surface string   `json:"surface"`
	Modules []Module `json:"modules"`
}

var embedded = sync.OnceValues(func() (ModulesFile, error) {
	var f ModulesFile
	if err := json.Unmarshal(surfaceModulesJSON, &f); err != nil {
		return ModulesFile{}, fmt.Errorf("surface_modules.json: %w", err)
	}
	return f, nil
})

// SurfaceModulesJSON is the embedded file as generated.
func SurfaceModulesJSON() []byte { return append([]byte(nil), surfaceModulesJSON...) }

// SurfaceModules are the embedded Surface modules, sorted by id, and the Surface version they
// were read from. The slice is shared: do not change it.
func SurfaceModules() ([]Module, string, error) {
	f, err := embedded()
	return f.Modules, f.Surface, err
}

// FindModule is the embedded Surface module with this id.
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
