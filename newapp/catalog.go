package newapp

import (
	"fmt"
	"io/fs"
	"path"
	"sort"

	"github.com/hollis-labs/manifold/folio"
	"github.com/hollis-labs/manifold/folio/service"
	"github.com/hollis-labs/manifold/scaffolding"
)

// catalog is Folio's bundled presets with Manifold's desk pack mounted beside them, as
// `folio --preset-pack <manifold>/scaffolding` sees them. Both are compiled in.
func catalog() (fs.FS, error) {
	cat, err := folio.WithPresetPacks(folio.BundledPresets, scaffolding.Presets)
	if err != nil {
		return nil, fmt.Errorf("mount Manifold's preset pack on Folio's presets: %w", err)
	}
	return cat, nil
}

// listPresets is what can start a Manifold app: every preset of the desk pack that is not a
// layer (manifold-desk, surface-desk, surface-app), and every Folio preset that is not a layer and composes
// one of the pack's presets (none at the pinned versions: Folio's presets compose only
// Folio's layers, so a Substrate app or a Go library is not a Surface app).
func listPresets(cat fs.FS) ([]Preset, error) {
	surface := map[string]bool{}
	entries, err := fs.ReadDir(scaffolding.Presets, "presets")
	if err != nil {
		return nil, fmt.Errorf("read Manifold's preset pack: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			surface[e.Name()] = true
		}
	}
	// LoadPreset finds every id of the catalog in the catalog: the user directory is never read.
	svc := service.New(service.Options{BundledFS: cat, FolioVersion: folio.Version, UserDir: "/nonexistent/manifold-newapp"})
	all, err := fs.ReadDir(cat, "presets")
	if err != nil {
		return nil, err
	}
	type loaded struct {
		layerOnly bool
		composes  []string
		p         Preset
	}
	byID := map[string]loaded{}
	for _, e := range all {
		if !e.IsDir() {
			continue
		}
		lp, err := svc.LoadPreset(e.Name())
		if err != nil {
			return nil, fmt.Errorf("preset %s: %w", e.Name(), err)
		}
		src := SourceFolio
		if surface[e.Name()] {
			src = SourceSurface
		}
		p := Preset{ID: lp.Preset.ID, Source: src, Version: lp.Preset.Version, Description: lp.Preset.Description, Inputs: []Input{}}
		for _, in := range lp.Preset.Inputs {
			i := Input{Name: in.Name, Type: in.Type, Required: in.Required, Default: in.Default, Description: in.Description, Enum: in.Values, Pattern: in.Pattern}
			// Keep each preset's own compatible SDK default.
			if e.Name() == "manifold-desk" {
				switch in.Name {
				case "go_version":
					i.Default = GoFloor
				case "surface_version":
					i.Default = SurfaceVersion
				case "collection_version":
					i.Default = CollectionVersion
				case "manifold_version":
					i.Default = GeneratorVersion
				}
			}
			if in.Name == "kind" && in.Default == "desk" {
				p.Desk = true
			}
			p.Inputs = append(p.Inputs, i)
		}
		l := loaded{layerOnly: lp.Preset.LayerOnly, p: p}
		for _, c := range lp.Preset.Composes {
			id := c.ID
			if c.Path != "" {
				id = path.Base(c.Path)
			}
			l.composes = append(l.composes, id)
		}
		byID[e.Name()] = l
	}
	// composesSurface: the preset is in Surface's pack or composes one that is.
	var composesSurface func(id string, seen map[string]bool) bool
	composesSurface = func(id string, seen map[string]bool) bool {
		if surface[id] {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		for _, c := range byID[id].composes {
			if composesSurface(c, seen) {
				return true
			}
		}
		return false
	}
	var out []Preset
	for id, l := range byID {
		if l.layerOnly || !composesSurface(id, map[string]bool{}) {
			continue
		}
		out = append(out, l.p)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].ID == "manifold-desk") != (out[j].ID == "manifold-desk") {
			return out[i].ID == "manifold-desk"
		}
		if out[i].Desk != out[j].Desk {
			return out[i].Desk
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}
