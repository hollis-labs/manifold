// Package scaffolding ships Manifold-maintained Surface project presets for Folio.
package scaffolding

import "embed"

// Presets is a trusted catalog mounted with folio.WithPresetPacks.
//
//go:embed all:presets
var Presets embed.FS
