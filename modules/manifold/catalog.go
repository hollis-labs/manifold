package manifold

import "github.com/hollis-labs/surface/module"

// The catalog: what can go into an app (Surface modules, presets, version lines).

// startCatalog registers the catalog's routes and services at Start.
func (m *mod) startCatalog(module.Host) {}

// stopCatalog releases what startCatalog holds.
func (m *mod) stopCatalog() {}

// catalogTools are the catalog's agent tools.
func (m *mod) catalogTools() []module.Tool { return nil }

// catalogViews are the catalog's desk views.
func catalogViews() []module.View { return nil }
