package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hollis-labs/manifold/manifest"
)

const (
	surfaceGoModule   = "github.com/hollis-labs/surface"
	substrateGoModule = "github.com/hollis-labs/substrate"
	surfaceNPMPrefix  = "@hollis-labs/surface-"
)

// Manifest is a parsed surface.yaml, or the header and expanded module set of a manifold.yaml.
type Manifest struct {
	App     string      `yaml:"app"`
	Title   string      `yaml:"title"`
	Addr    string      `yaml:"addr"`
	Auth    string      `yaml:"auth"`
	Modules []ModuleRef `yaml:"modules"`
}

// ModuleRef is a module entry: a plain id, or a mapping with id, import and web (Surface's
// cmd/surface moduleRef).
type ModuleRef struct {
	ID     string `yaml:"id"`
	Import string `yaml:"import"`
	Web    string `yaml:"web"`
}

// UnmarshalYAML takes "notes" as well as {id: notes, import: ..., web: ...}.
func (m *ModuleRef) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		m.ID = n.Value
		return nil
	}
	type plain ModuleRef
	return n.Decode((*plain)(m))
}

// ErrNotManifest is a surface.yaml or manifold.yaml that parses but names no app: another
// tool's file.
var ErrNotManifest = errors.New("no app: key")

// ParseSurfaceYAML reads a surface.yaml.
func ParseSurfaceYAML(raw []byte) (Manifest, error) {
	var m Manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("surface.yaml: %w", err)
	}
	if m.App == "" {
		return m, ErrNotManifest
	}
	return m, nil
}

// ParseManifoldYAML reads a manifold.yaml: its header, and its module set expanded against
// Manifold's core set (core modules not available yet are left out, as `manifold generate`
// leaves them out). A manifest that does not parse or expand comes back with what could be
// read of its header and no modules, and the error. A manifold.yaml with no app: key is
// another tool's file (ErrNotManifest).
func ParseManifoldYAML(raw []byte) (Manifest, error) {
	var head struct {
		App   string `yaml:"app"`
		Title string `yaml:"title"`
		Addr  string `yaml:"addr"`
		Auth  string `yaml:"auth"`
	}
	if err := yaml.Unmarshal(raw, &head); err != nil {
		return Manifest{}, fmt.Errorf("manifold.yaml: %w", err)
	}
	m := Manifest{App: head.App, Title: head.Title, Addr: head.Addr, Auth: head.Auth}
	if m.App == "" {
		return m, ErrNotManifest
	}
	man, err := manifest.Parse(raw)
	if err != nil {
		return m, err
	}
	refs, _, err := manifest.Expand(man, manifest.DefaultCore())
	if err != nil {
		return m, fmt.Errorf("manifold.yaml: %w", err)
	}
	for _, r := range refs {
		m.Modules = append(m.Modules, ModuleRef{ID: r.ID, Import: r.Import, Web: r.Web})
	}
	return m, nil
}

// ParseGoMod reads the module path, the versions of Surface and Substrate it requires, and
// which hollis-labs modules a replace directive redirects. It reads only what it needs: the
// module, require and replace directives, in block or single-line form.
func ParseGoMod(raw []byte) (GoPins, error) {
	var g GoPins
	block := ""
	seen := false
	for _, line := range strings.Split(string(raw), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if block != "" {
			if f[0] == ")" {
				block = ""
				continue
			}
			g.apply(block, f)
			continue
		}
		switch f[0] {
		case "module":
			if len(f) >= 2 {
				g.Module = strings.Trim(f[1], `"`)
				seen = true
			}
		case "require", "replace":
			if len(f) >= 2 && f[1] == "(" {
				block = f[0]
				continue
			}
			g.apply(f[0], f[1:])
		}
	}
	if !seen {
		return g, errors.New("go.mod: no module directive")
	}
	sort.Strings(g.Replaced)
	return g, nil
}

func (g *GoPins) apply(directive string, f []string) {
	if len(f) < 2 {
		return
	}
	path := strings.Trim(f[0], `"`)
	switch directive {
	case "require":
		switch path {
		case surfaceGoModule:
			g.Surface = f[1]
		case substrateGoModule:
			g.Substrate = f[1]
		}
	case "replace":
		if strings.HasPrefix(path, "github.com/hollis-labs/") && !contains(g.Replaced, path) {
			g.Replaced = append(g.Replaced, path)
		}
	}
}

// ParsePackageJSON lists the @hollis-labs/surface-* dependencies of one package.json.
func ParsePackageJSON(file string, raw []byte) ([]NPMPin, error) {
	var p struct {
		Name            string            `json:"name"`
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		PeerDeps        map[string]string `json:"peerDependencies"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	var out []NPMPin
	add := func(deps map[string]string, dev bool) {
		for name, spec := range deps {
			if !strings.HasPrefix(name, surfaceNPMPrefix) {
				continue
			}
			v, exact := npmSpecVersion(spec)
			out = append(out, NPMPin{File: file, Package: name, Spec: spec, Version: v, Exact: exact, Dev: dev})
		}
	}
	add(p.Dependencies, false)
	add(p.DevDependencies, true)
	sort.Slice(out, func(i, j int) bool { return out[i].Package < out[j].Package })
	return out, nil
}

// npmSpecVersion is the version a dependency spec names and whether it names it exactly.
// "0.27.2" is exact; "^0.27.2", "~0.27.2", ">=0.27.2" name 0.27.2 inexactly; "workspace:*",
// "file:..", "latest" or a URL name none.
func npmSpecVersion(spec string) (string, bool) {
	s := strings.TrimSpace(spec)
	if v := canonical(s); v != "" {
		return strings.TrimPrefix(v, "v"), true
	}
	for _, p := range []string{"^", "~", ">=", "="} {
		if strings.HasPrefix(s, p) {
			if v := canonical(strings.TrimSpace(strings.TrimPrefix(s, p))); v != "" {
				return strings.TrimPrefix(v, "v"), p == "="
			}
		}
	}
	return "", false
}

// ParseUILock reads ui.lock.json.
func ParseUILock(file string, raw []byte) (LockPin, error) {
	var l struct {
		Registry string                     `json:"registry"`
		Ref      string                     `json:"ref"`
		Items    map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &l); err != nil {
		return LockPin{}, fmt.Errorf("%s: %w", file, err)
	}
	return LockPin{Path: file, Ref: l.Ref, Registry: l.Registry, Items: len(l.Items)}, nil
}

// ParseDeployYAML reads deploy.yaml (fleet-deploy/v1): its schema, app and target ids.
func ParseDeployYAML(file string, raw []byte) (DeployInfo, error) {
	var d struct {
		Schema  string `yaml:"schema"`
		App     string `yaml:"app"`
		Targets []struct {
			ID      string `yaml:"id"`
			Binary  string `yaml:"binary"`
			Restart []struct {
				Via      string `yaml:"via"`
				Resource string `yaml:"resource"`
			} `yaml:"restart"`
		} `yaml:"targets"`
	}
	if err := yaml.Unmarshal(raw, &d); err != nil {
		return DeployInfo{Path: file}, fmt.Errorf("%s: %w", file, err)
	}
	out := DeployInfo{Path: file, Schema: d.Schema, App: d.App, Targets: []string{}}
	for _, t := range d.Targets {
		if t.ID != "" {
			out.Targets = append(out.Targets, t.ID)
		}
		if t.Binary != "" && !contains(out.Binaries, t.Binary) {
			out.Binaries = append(out.Binaries, t.Binary)
		}
		for _, r := range t.Restart {
			if r.Via == "cerberus" && r.Resource != "" && !contains(out.Resources, r.Resource) {
				out.Resources = append(out.Resources, r.Resource)
			}
		}
	}
	return out, nil
}

// ParseVersionReport reads a /api/version answer.
func ParseVersionReport(raw []byte) (VersionReport, error) {
	var v VersionReport
	if err := json.Unmarshal(raw, &v); err != nil {
		return VersionReport{}, fmt.Errorf("/api/version: %w", err)
	}
	return v, nil
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
