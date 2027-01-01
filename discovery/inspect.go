// Package discovery connects app-selected metadata to a read-only, offline entry path.
// It does not inspect a fleet, contact providers, execute generators or start an app.
package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hollis-labs/manifold/manifest"
	"golang.org/x/mod/modfile"
	gomodule "golang.org/x/mod/module"
)

type Diagnostic struct {
	Area       string `json:"area"`
	Status     string `json:"status"`
	Message    string `json:"message"`
	NextAction string `json:"next_action,omitempty"`
}

// Contract distinguishes direct requirements from the effective app/tool graph.
// Replacement sources are explicit; docs never silently fall back to default-branch content.
type Contract struct {
	Module      string   `json:"module"`
	Declared    string   `json:"declared,omitempty"`
	Effective   string   `json:"effective,omitempty"`
	Status      string   `json:"status"`
	Source      string   `json:"source,omitempty"`
	Replacement string   `json:"replacement,omitempty"`
	Docs        []string `json:"docs"`
}

type WebContract struct {
	Package   string `json:"package"`
	Declared  string `json:"declared"`
	Installed string `json:"installed,omitempty"`
	Source    string `json:"source,omitempty"`
	Status    string `json:"status"`
}

// Alternative records a competing implementation without changing source precedence.
// Web availability is observable offline. Behavior and data compatibility need review.
type Alternative struct {
	Source  string   `json:"source"`
	Import  string   `json:"import"`
	Web     string   `json:"web,omitempty"`
	Missing []string `json:"missing,omitempty"`
}

type Module struct {
	Alternatives []Alternative `json:"alternatives,omitempty"`
	Missing      []string      `json:"missing,omitempty"`
	ID           string        `json:"id"`
	Import       string        `json:"import,omitempty"`
	Web          string        `json:"web,omitempty"`
	Ownership    string        `json:"ownership"`
	Source       string        `json:"source,omitempty"`
	Status       string        `json:"status"`
}

type Report struct {
	SchemaVersion   int                   `json:"schema_version"`
	Status          string                `json:"status"`
	Root            string                `json:"root"`
	Manifest        string                `json:"manifest"`
	App             string                `json:"app"`
	AppModule       string                `json:"app_module"`
	Auth            string                `json:"auth"`
	Web             []WebContract         `json:"web_contracts"`
	UIRegistryRef   string                `json:"ui_registry_ref,omitempty"`
	SourceSelection string                `json:"source_selection"`
	Runtime         []Contract            `json:"runtime_contracts"`
	Tools           []Contract            `json:"tool_contracts"`
	Sources         []manifest.SharedTree `json:"sources"`
	Modules         []Module              `json:"modules"`
	RegistryItems   []string              `json:"registry_items"`
	Diagnostics     []Diagnostic          `json:"diagnostics"`
}

// Inspect reports what can be learned locally. Status partial means useful metadata
// was unavailable, not a passing conformance check. Fatal input errors return an error.
func Inspect(ctx context.Context, root, file string) (*Report, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if file == "" {
		file, err = manifest.FindDefault(root)
		if err != nil {
			return nil, err
		}
	} else if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	file, err = filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	// The manifest's nearest Go module owns it, as in Describe/CheckDir.
	root, err = moduleRoot(filepath.Dir(file))
	if err != nil {
		return nil, err
	}
	m, warnings, err := manifest.Load(file)
	if err != nil {
		return nil, err
	}
	mf, err := readMod(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	if mf.Module == nil {
		return nil, errors.New("app go.mod has no module declaration")
	}
	r := &Report{SchemaVersion: 1, Status: "complete", Root: root, Manifest: file,
		App: m.App, AppModule: mf.Module.Mod.Path, Auth: m.Auth,
		Runtime: []Contract{}, Tools: []Contract{}, Sources: []manifest.SharedTree{},
		Modules: []Module{}, RegistryItems: []string{}, Diagnostics: []Diagnostic{}}
	if r.Auth == "" {
		r.Auth = manifest.DefaultAuth
	}
	for _, warning := range warnings {
		r.note("manifest", "warning", warning, "")
	}
	graph, graphErr := manifest.InspectGraph(ctx, root)
	r.Runtime = contracts(mf, graph, graphErr)
	for _, c := range r.Runtime {
		if c.Status == "source_unavailable" {
			r.note("source:"+c.Module, "unknown", "Effective selection is known but its source is not downloaded.",
				"Explicitly prepare app dependencies with GOWORK=off go mod download; use the selected release URL until then, never default-branch docs.")
		}
	}
	if graphErr != nil {
		r.note("runtime_graph", "unknown", "Effective app graph unavailable offline; declared requirements are not proof of effective selection.",
			"From the app root, explicitly run GOWORK=off go mod download all. Check GOTOOLCHAIN=local go version and retry with the selected Go bin directory on PATH.")
	}
	toolFile := filepath.Join(root, "tools", "go.mod")
	if tf, err := readMod(toolFile); err == nil {
		tg, te := manifest.InspectGraph(ctx, filepath.Dir(toolFile))
		r.Tools = contracts(tf, tg, te)
		for _, c := range r.Tools {
			if c.Status == "source_unavailable" {
				r.note("tool_source:"+c.Module, "unknown", "Selected tool source is unavailable offline.",
					"Prepare the selected isolated tool dependencies explicitly; do not change the app runtime graph.")
			}
		}
		if te != nil {
			r.note("tool_graph", "unknown", "Isolated tool graph unavailable offline.",
				"Prepare the selected tools explicitly: GOWORK=off go mod download -modfile=tools/go.mod. This does not prepare the app graph.")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		r.note("tool_graph", "unknown", "Cannot read tools/go.mod.", "Review the app's isolated tool module.")
	} else {
		r.note("tool_graph", "not_present", "No tools/go.mod; this checkout may build its own tool or use a different documented entry point.", "Read this app's AGENTS.md and Makefile; do not add management tools to the runtime graph.")
	}
	dirs := map[string]string{}
	for _, g := range graph {
		dirs[g.Path] = g.Dir
	}
	find := func(_ string, module string) (string, error) {
		if graphErr != nil {
			return "", errors.New("effective app graph unavailable offline")
		}
		if dir := dirs[module]; dir != "" {
			return dir, nil
		}
		return "", fmt.Errorf("selected source %s unavailable offline; explicitly prepare app dependencies", module)
	}
	r.inspectWeb()
	r.SourceSelection = "explicit"
	r.Sources = m.Modules.Sources
	if r.Sources == nil {
		r.SourceSelection = "compatibility_default"
		r.Sources = manifest.DefaultSources(root)
	}
	refs, ws, err := manifest.Expand(m, manifest.DefaultCore())
	if err != nil {
		return nil, err
	}
	for _, w := range ws {
		r.note("modules", "warning", w, "")
	}
	sources := manifest.SourcesFrom(root, r.AppModule, find, r.Sources)
	for _, ref := range refs {
		mods, resolveErr := manifest.Resolve([]manifest.ModuleRef{ref}, sources)
		if resolveErr != nil {
			r.Modules = append(r.Modules, Module{ID: ref.ID, Import: ref.Import, Web: ref.Web, Ownership: "unknown", Status: "unknown"})
			r.note("module:"+ref.ID, "unknown", resolveErr.Error(), "Prepare selected app sources explicitly, then inspect again; review manifold.yaml if selection is invalid.")
			continue
		}
		mod := mods[0]
		x := Module{ID: mod.ID, Import: mod.Import, Web: mod.Web, Ownership: "external", Status: "resolved"}
		owner := owningModule(mod.Import, graph)
		if strings.HasPrefix(mod.Import, r.AppModule+"/") && (owner == "" || owner == r.AppModule) {
			x.Ownership, x.Source = "app", filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(mod.Import, r.AppModule+"/")))
		} else {
			x.Source = owner
		}
		for _, source := range sources {
			other, ok, err := source.Lookup(ref.ID)
			if err != nil {
				r.note("alternatives:"+ref.ID, "unknown", source.Name()+": "+err.Error(), "Prepare the declared source before comparing implementations. Keep the selected module.")
				continue
			}
			if !ok || other.Import == mod.Import && other.Web == mod.Web {
				continue
			}
			alt := Alternative{Source: source.Name(), Import: other.Import, Web: other.Web}
			if other.Web == "" && mod.Web != "" {
				alt.Missing = []string{"web"}
			}
			if other.Web != "" && mod.Web == "" {
				x.Missing = []string{"web"}
			}
			x.Alternatives = append(x.Alternatives, alt)
		}
		if len(x.Alternatives) > 0 {
			r.note("alternatives:"+ref.ID, "review", "More than one source provides "+ref.ID+". Selected "+x.Import+".", "Compare views, tools, data, drafts and references before changing ownership. No selection changed.")
		}
		r.Modules = append(r.Modules, x)
	}
	// Reuse the authoritative declaration/registry resolver, without generating output.
	d, err := manifest.Describe(file, manifest.Options{Dir: find})
	if err != nil {
		r.note("source_declaration", "unknown", "Full source declaration unavailable; module rows preserve individually resolved selections.", "Resolve selected source diagnostics, then run the normal generation/check loop.")
	} else if _, err := os.Stat(filepath.Join(root, "package.json")); errors.Is(err, os.ErrNotExist) {
		r.note("ui_requirements", "not_present", "No app package.json; no desktop UI dependency inspection was requested.", "Use this app's own service/build instructions.")
	} else if items, err := d.Sources.RequiredRegistryItems(root); err != nil {
		r.note("ui_requirements", "unknown", "Selected page UI requirement metadata is unavailable or invalid.", "Use the app's documented npm install/setup step, then generate --install-ui and make check; inspect never installs UI dependencies.")
	} else {
		r.RegistryItems = items
	}
	r.note("conformance", "not_run", "Inspection does not establish generated-output freshness, UI installation, build or security conformance.", "Run the app's full make check. manifold check --no-generate deliberately skips generated.current.")
	r.note("preset_provenance", "not_run", "Preset drift is owned by Folio, not duplicated here.", "Use the selected Folio: folio inspect <target-dir> --json; exit zero means a report was produced, not absence of drift.")
	r.note("live_app", "not_run", "Live tools are separate from local source inspection and may require a running app and authentication.", "Use the app binary's tools --help and call --help, then its authenticated client commands. Do not start a service merely to inspect source.")
	return r, nil
}

func (r *Report) note(area, status, message, next string) {
	r.Diagnostics = append(r.Diagnostics, Diagnostic{area, status, message, next})
	if status == "unknown" {
		r.Status = "partial"
	}
}

func readMod(file string) (*modfile.File, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return modfile.ParseLax(file, raw, nil)
}

func moduleRoot(dir string) (string, error) {
	for {
		if fi, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !fi.IsDir() {
			return dir, nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", errors.New("no go.mod at or above manifest")
		}
		dir = up
	}
}

func contracts(f *modfile.File, graph []manifest.GraphModule, graphErr error) []Contract {
	declared := map[string]string{}
	wanted := map[string]bool{}
	for _, q := range f.Require {
		declared[q.Mod.Path] = q.Mod.Version
		if !q.Indirect || frameworkContract(q.Mod.Path) {
			wanted[q.Mod.Path] = true
		}
	}
	// Shared framework contracts can be transitive without becoming a second pin authority.
	for _, g := range graph {
		if frameworkContract(g.Path) {
			wanted[g.Path] = true
		}
	}
	effective := map[string]manifest.GraphModule{}
	for _, g := range graph {
		effective[g.Path] = g
	}
	out := []Contract{}
	for path := range wanted {
		c := Contract{Module: path, Declared: declared[path], Status: "unknown", Docs: []string{}}
		g, ok := effective[path]
		if ok && graphErr == nil {
			c.Status, c.Effective, c.Source = "selected", g.Version, g.Dir
			docPath, docVersion := g.Path, g.Version
			if g.Replace != nil {
				c.Replacement = g.Replace.Path
				if g.Replace.Version != "" {
					c.Replacement += "@" + g.Replace.Version
				}
				docPath, docVersion = g.Replace.Path, g.Replace.Version
			}
			if g.Dir != "" {
				for _, rel := range []string{"README.md", "AGENTS.md", "docs/writing-a-module.md", "docs/building-a-view.md", "docs/gui.md", "docs/sign-in.md", "manifest/README.md"} {
					p := filepath.Join(g.Dir, filepath.FromSlash(rel))
					if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
						c.Docs = append(c.Docs, p)
					}
				}
			}
			if url := selectedURL(docPath, docVersion); url != "" {
				c.Docs = append(c.Docs, url)
			}
			if g.Dir == "" {
				c.Status = "source_unavailable"
			}
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Module < out[j].Module })
	return out
}

func selectedURL(path, version string) string {
	parts := strings.Split(path, "/")
	if len(parts) < 3 || parts[0] != "github.com" || version == "" {
		return ""
	}
	ref := version
	if gomodule.IsPseudoVersion(version) {
		rev, err := gomodule.PseudoVersionRev(version)
		if err != nil {
			return ""
		}
		ref = rev
	} else if len(parts) > 3 {
		suffix := strings.Join(parts[3:], "/")
		// Semantic import major suffixes are not repository subdirectories.
		if last := parts[len(parts)-1]; strings.HasPrefix(last, "v") && len(last) > 1 && last[1] >= '0' && last[1] <= '9' {
			suffix = strings.Join(parts[3:len(parts)-1], "/")
		}
		if suffix != "" {
			ref = suffix + "/" + version
		}
	}
	url := "https://github.com/" + strings.Join(parts[1:3], "/") + "/tree/" + ref
	if len(parts) > 3 {
		dirs := parts[3:]
		if last := dirs[len(dirs)-1]; strings.HasPrefix(last, "v") && len(last) > 1 && last[1] >= '0' && last[1] <= '9' {
			dirs = dirs[:len(dirs)-1]
		}
		if len(dirs) > 0 {
			url += "/" + strings.Join(dirs, "/")
		}
	}
	return url
}

// Only framework dependency versions are read, never scripts, settings or npm credentials.
func (r *Report) inspectWeb() {
	r.Web = []WebContract{}
	raw, err := os.ReadFile(filepath.Join(r.Root, "package.json"))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var pkg struct {
		Dependencies    map[string]string
		DevDependencies map[string]string
	}
	if err != nil || json.Unmarshal(raw, &pkg) != nil {
		r.note("web_contracts", "unknown", "Cannot read app package.json dependency metadata.", "Review package.json; inspection does not install or repair packages.")
		return
	}
	wanted := map[string]string{}
	for _, group := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
		for name, version := range group {
			if strings.HasPrefix(name, "@hollis-labs/surface-") {
				wanted[name] = version
			}
		}
	}
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	sort.Strings(names)
	missing := false
	for _, name := range names {
		c := WebContract{Package: name, Declared: wanted[name], Status: "source_unavailable"}
		dir := filepath.Join(r.Root, "node_modules", filepath.FromSlash(name))
		if raw, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
			var installed struct{ Name, Version string }
			if json.Unmarshal(raw, &installed) == nil && installed.Name == name && installed.Version != "" {
				c.Source, c.Installed, c.Status = dir, installed.Version, "installed"
			}
		}
		if c.Status != "installed" {
			missing = true
		}
		r.Web = append(r.Web, c)
	}
	if missing {
		r.note("web_contracts", "unknown", "Some selected web packages are not installed; declarations do not prove installed types or exports.",
			"Use this app's explicit npm/setup workflow, then inspect actual selected package exports/types and run make check.")
	}
	raw, err = os.ReadFile(filepath.Join(r.Root, "ui.lock.json"))
	if err == nil {
		var lock struct{ Ref string }
		if json.Unmarshal(raw, &lock) == nil && lock.Ref != "" {
			r.UIRegistryRef = lock.Ref
		} else {
			r.note("ui_registry", "unknown", "Cannot identify the selected UI registry ref.", "Review ui.lock.json and use the app's UI verification command.")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		r.note("ui_registry", "unknown", "Cannot read UI lock metadata.", "Review ui.lock.json permissions.")
	}
}

func frameworkContract(path string) bool {
	return path == "github.com/hollis-labs/surface" || path == "github.com/hollis-labs/substrate" || path == manifest.Collection.Module || path == "github.com/hollis-labs/manifold"
}

// owningModule follows Go's longest module-prefix rule. A separately selected
// nested module is not app-owned merely because its import shares the app namespace.
func owningModule(importPath string, graph []manifest.GraphModule) string {
	owner := ""
	for _, g := range graph {
		if (importPath == g.Path || strings.HasPrefix(importPath, g.Path+"/")) && len(g.Path) > len(owner) {
			owner = g.Path
		}
	}
	return owner
}
