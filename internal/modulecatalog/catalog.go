// Package modulecatalog holds the catalog data shared by source resolution and catalog readers.
package modulecatalog

// Module is one cataloged module: its package, frontend requirements and manifest metadata.
type Module struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	About string `json:"about,omitempty"`
	// Package is the Go import path that registers it.
	Package string `json:"package"`
	// Web is the entry relative to the collection root; empty for a server-only module.
	Web           string    `json:"web,omitempty"`
	RegistryItems []string  `json:"registryItems,omitempty"`
	Views         []View    `json:"views"`
	Commands      []Command `json:"commands"`
	Tools         []Tool    `json:"tools"`
	Settings      []Setting `json:"settings"`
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

// ModulesFile is the generated collection envelope: the producer SDK version and modules.
type ModulesFile struct {
	Surface string   `json:"surface"`
	Modules []Module `json:"modules"`
}
