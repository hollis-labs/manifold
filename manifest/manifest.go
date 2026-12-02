// Package manifest reads a Manifold app's manifest, cmd/<app>/manifold.yaml, and turns it into
// the explicit app description Surface's generator takes.
//
// A manifest names the app (app, title, addr, auth), the view it opens on an empty desk
// (home), its module set (modules: the core set or none, plus add, minus remove), its menu
// (groups, item placement and pins) and its developer-only views (dev_only). Parsing is strict:
// an unknown key is an error. manifold.schema.json in this directory is the same schema for
// editors.
//
// The module set is expanded against Manifold's core set (modules/core.yaml, see [Expand]),
// and each module is resolved to a Go import path and a page entry from an ordered list of
// sources: the app's own modules/<id> first, then the shared module trees (see [Resolve] and
// [SharedModules]). [Generate] does all of it and calls Surface's generator.
//
// During the move from surface.yaml, a surface.yaml is still read ([ParseSurfaceYAML]): its
// modules become `core: none` plus `add:`, with a deprecation warning.
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	gen "github.com/hollis-labs/surface/generate"
)

// File names of an app manifest.
const (
	// FileName is the app manifest.
	FileName = "manifold.yaml"
	// LegacyFileName is the manifest Surface's own generator reads, still read during the move.
	LegacyFileName = "surface.yaml"
)

// Values of modules.core.
const (
	CoreDefault = "default"
	CoreNone    = "none"
)

// Values of auth.
const (
	AuthOff      = "off"
	AuthIdentity = "identity"
)

// DefaultAuth is the auth of a manifest that names none. It is off, as surface.yaml's is
// today; the design makes identity the default, and phase 6 (accounts and connections) decides
// when that changes. A manifest that says `auth: off` explicitly gives a reason; one that says
// nothing does not, until the default moves.
const DefaultAuth = AuthOff

// Manifest is manifold.yaml.
type Manifest struct {
	// App is the binary's name: lower case letters, digits and dashes, starting with a letter.
	App string `yaml:"app"`
	// Title is how a person reads the app's name ("" = App).
	Title string `yaml:"title,omitempty"`
	// Addr is the default listen address ("" = Surface's default).
	Addr string `yaml:"addr,omitempty"`
	// Auth is "off" or "identity" ("" = DefaultAuth). An explicit "off" needs Reason.
	Auth string `yaml:"auth,omitempty"`
	// Reason says why the app turns accounts off.
	Reason string `yaml:"reason,omitempty"`
	// Home is the view opened on an empty desk ("" = none).
	Home string `yaml:"home,omitempty"`
	// Modules is the app's module set.
	Modules Modules `yaml:"modules,omitempty"`
	// Menu is the app's menu declaration (nil = the page's defaults).
	Menu *Menu `yaml:"menu,omitempty"`
	// DevOnly are the views shown only in developer mode.
	DevOnly []string `yaml:"dev_only,omitempty"`
	// Log is Substrate's logging block, passed through.
	Log map[string]any `yaml:"log,omitempty"`

	// Source is the base name of the file the manifest was read from (FileName or
	// LegacyFileName); "" for a manifest parsed from bytes.
	Source string `yaml:"-"`
}

// Modules is the module set: Core (the core set or none), plus Add, minus Remove.
type Modules struct {
	// Sources explicitly selects shared trees from the app's Go graph. Nil retains the legacy Surface tree.
	Sources []SharedTree `yaml:"sources,omitempty"`
	// Core is "default" (Manifold's core set) or "none" ("" = default). "none" needs Reason.
	Core string `yaml:"core,omitempty"`
	// Reason says why the app leaves the core set out.
	Reason string `yaml:"reason,omitempty"`
	// Add are modules on top of the core set, in start order after it.
	Add []ModuleRef `yaml:"add,omitempty"`
	// Remove are modules of the set the app leaves out, each with a reason.
	Remove []Removal `yaml:"remove,omitempty"`
}

// ModuleRef is an added module: a plain id, or a mapping that may name where it comes from.
// Import and Web, when given, win over what the sources resolve.
type ModuleRef struct {
	ID     string `yaml:"id" json:"id"`
	Import string `yaml:"import,omitempty" json:"import,omitempty"`
	Web    string `yaml:"web,omitempty" json:"web,omitempty"`
}

// Removal is a module the app leaves out, and why.
type Removal struct {
	ID     string `yaml:"id"`
	Reason string `yaml:"reason"`
}

// Menu is the app's menu declaration.
type Menu struct {
	Groups []MenuGroup `yaml:"groups,omitempty"`
	Items  []MenuItem  `yaml:"items,omitempty"`
	Pins   []MenuPin   `yaml:"pins,omitempty"`
}

// MenuGroup is a group of the menu; Parent is another group's id, or "" for the top level.
type MenuGroup struct {
	ID     string `yaml:"id"`
	Title  string `yaml:"title"`
	Parent string `yaml:"parent,omitempty"`
	Order  *int   `yaml:"order"`
}

// MenuItem places a view: in Group, at Order, optionally Hidden or under another Title.
type MenuItem struct {
	View   string `yaml:"view"`
	Group  string `yaml:"group,omitempty"`
	Order  int    `yaml:"order,omitempty"`
	Hidden bool   `yaml:"hidden,omitempty"`
	Title  string `yaml:"title,omitempty"`
}

// MenuPin is a pinned menu entry: View opened with Args, drawn with Icon and Label.
type MenuPin struct {
	View  string         `yaml:"view"`
	Args  map[string]any `yaml:"args,omitempty"`
	Icon  string         `yaml:"icon"`
	Label string         `yaml:"label"`
}

// UnmarshalYAML takes "notes" as well as {id: notes, import: ..., web: ...}, and rejects an
// unknown key in the mapping (yaml.v3 does not carry KnownFields into a custom unmarshaler).
func (m *ModuleRef) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		m.ID = n.Value
		return nil
	}
	type plain ModuleRef
	return strictDecode(n, (*plain)(m), "id", "import", "web")
}

// strictDecode decodes the mapping n into v after checking each key is one of keys.
func strictDecode(n *yaml.Node, v any, keys ...string) error {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			ok := false
			for _, want := range keys {
				if k.Value == want {
					ok = true
					break
				}
			}
			if !ok {
				return fmt.Errorf("line %d: field %s not found in a module entry (id, import, web)", k.Line, k.Value)
			}
		}
	}
	return n.Decode(v)
}

// Parse reads manifold.yaml strictly (an unknown key is an error) and checks it.
func Parse(raw []byte) (*Manifest, error) {
	m, err := Decode(raw)
	if err != nil {
		return nil, err
	}
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", FileName, err)
	}
	return m, nil
}

// Decode reads manifold.yaml strictly (an unknown key is an error) without checking it: for a
// caller that reports Validate's problems one by one, as `manifold check` does.
func Decode(raw []byte) (*Manifest, error) {
	var m Manifest
	if err := decodeStrict(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", FileName, err)
	}
	m.Source = FileName
	return &m, nil
}

// ReasonError is a problem Validate reports because an opt-out has no reason: `auth: off`
// (Field "auth"), `core: none` or a `remove:` entry (Field "modules"). Its text is the
// problem; errors.As finds it in Validate's joined error (see Problems).
type ReasonError struct {
	Field string
	Msg   string
}

func (e *ReasonError) Error() string { return e.Msg }

// Problems splits an error Validate returned into its problems, one per entry.
func Problems(err error) []error {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return j.Unwrap()
	}
	return []error{err}
}

// decodeStrict decodes one YAML document into v, rejecting unknown keys and an empty file.
func decodeStrict(raw []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the file is empty")
		}
		return err
	}
	return nil
}

// legacy is surface.yaml, exactly as Surface's cmd/surface reads it.
type legacy struct {
	App     string         `yaml:"app"`
	Title   string         `yaml:"title"`
	Addr    string         `yaml:"addr"`
	Modules []ModuleRef    `yaml:"modules"`
	Log     map[string]any `yaml:"log"`
	Auth    string         `yaml:"auth"`
}

// legacyReason is the reason recorded for what a surface.yaml cannot say: it lists every
// module itself (core: none), and its auth has no reason.
const legacyReason = "described by surface.yaml, which lists every module itself"

// DeprecationWarning is the warning for an app still described by surface.yaml.
const DeprecationWarning = "surface.yaml is deprecated: describe the app in manifold.yaml beside it " +
	"(its modules become `modules: {core: none, reason: ..., add: [...]}`, or take the core set with `core: default`)"

// ParseSurfaceYAML reads a surface.yaml as a manifest: its modules become `core: none` plus
// `add:` in the same order, and its other fields carry over. Callers warn with
// DeprecationWarning.
func ParseSurfaceYAML(raw []byte) (*Manifest, error) {
	var l legacy
	if err := decodeStrict(raw, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", LegacyFileName, err)
	}
	m := &Manifest{
		App: l.App, Title: l.Title, Addr: l.Addr, Auth: l.Auth, Log: l.Log, Source: LegacyFileName,
		Modules: Modules{Core: CoreNone, Reason: legacyReason, Add: l.Modules},
	}
	if m.Auth == AuthOff {
		m.Reason = legacyReason
	}
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", LegacyFileName, err)
	}
	return m, nil
}

// Load reads the manifest in path: a surface.yaml (by its name) through ParseSurfaceYAML,
// with the deprecation warning, and any other file as manifold.yaml.
func Load(path string) (m *Manifest, warnings []string, err error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the developer's own manifest
	if err != nil {
		return nil, nil, err
	}
	if filepath.Base(path) == LegacyFileName {
		m, err = ParseSurfaceYAML(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", path, stripPrefix(err, LegacyFileName))
		}
		return m, []string{path + ": " + DeprecationWarning}, nil
	}
	m, err = Parse(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, stripPrefix(err, FileName))
	}
	m.Source = filepath.Base(path)
	return m, nil, nil
}

// stripPrefix drops the "<name>: " a parse error starts with, for an error that names the
// whole path instead.
func stripPrefix(err error, name string) error {
	if s, ok := strings.CutPrefix(err.Error(), name+": "); ok {
		return errors.New(s)
	}
	return err
}

// Validate checks the manifest's own consistency: ids, the reasons opting out needs, and the
// menu. It reports every problem, joined. Whether the module set expands is Expand's to say.
func (m *Manifest) Validate() error {
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	needReason := func(field, format string, a ...any) {
		errs = append(errs, &ReasonError{Field: field, Msg: fmt.Sprintf(format, a...)})
	}

	if m.App == "" {
		fail("app is required")
	} else if !gen.ValidID(m.App) {
		fail("app %q: must be lower case letters, digits and dashes, starting with a letter", m.App)
	}
	switch m.Auth {
	case "", AuthIdentity:
		if m.Reason != "" {
			fail("reason explains auth: off, and auth is %s", or(m.Auth, "not set"))
		}
	case AuthOff:
		if strings.TrimSpace(m.Reason) == "" {
			needReason("auth", "auth: off needs a reason: why this app has no accounts")
		}
	default:
		fail("auth %q: must be off or identity", m.Auth)
	}
	if strings.TrimSpace(m.Home) != m.Home {
		fail("home %q has surrounding spaces", m.Home)
	}

	switch m.Modules.Core {
	case "", CoreDefault:
		if m.Modules.Reason != "" {
			fail("modules.reason explains core: none, and core is %s", CoreDefault)
		}
	case CoreNone:
		if strings.TrimSpace(m.Modules.Reason) == "" {
			needReason("modules", "modules: core: none needs a reason: why this app leaves Manifold's core set out")
		}
	default:
		fail("modules.core %q: must be default or none", m.Modules.Core)
	}
	seenSources := map[string]bool{}
	seenPrefixes := map[string]bool{}
	for i, source := range m.Modules.Sources {
		if err := source.Validate(); err != nil {
			fail("modules.sources[%d]: %v", i, err)
		}
		if seenSources[source.Module] || seenPrefixes[source.WebPrefix] {
			fail("modules.sources[%d]: duplicate module or web prefix", i)
		}
		seenSources[source.Module], seenPrefixes[source.WebPrefix] = true, true
	}
	for i, a := range m.Modules.Add {
		if !gen.ValidID(a.ID) {
			fail("modules.add[%d]: module id %q is not valid", i, a.ID)
		}
	}
	removed := map[string]bool{}
	for i, r := range m.Modules.Remove {
		switch {
		case !gen.ValidID(r.ID):
			fail("modules.remove[%d]: module id %q is not valid", i, r.ID)
		case removed[r.ID]:
			fail("modules.remove: %s is removed twice", r.ID)
		}
		removed[r.ID] = true
		if strings.TrimSpace(r.Reason) == "" {
			needReason("modules", "modules.remove: removing %s needs a reason", or(r.ID, fmt.Sprintf("[%d]", i)))
		}
	}

	seen := map[string]bool{}
	for _, v := range m.DevOnly {
		switch {
		case v == "":
			fail("dev_only: an empty view id")
		case seen[v]:
			fail("dev_only: %s is listed twice", v)
		}
		seen[v] = true
	}
	if m.Menu != nil {
		m.Menu.validate(fail)
	}
	return errors.Join(errs...)
}

func (mn *Menu) validate(fail func(string, ...any)) {
	groups := map[string]bool{}
	for i, g := range mn.Groups {
		switch {
		case g.ID == "":
			fail("menu.groups[%d]: id is required", i)
		case groups[g.ID]:
			fail("menu.groups: %s is declared twice", g.ID)
		}
		groups[g.ID] = true
		if g.Title == "" {
			fail("menu.groups: %s needs a title", or(g.ID, fmt.Sprintf("[%d]", i)))
		}
		if g.Order == nil {
			fail("menu.groups: %s needs an order", or(g.ID, fmt.Sprintf("[%d]", i)))
		}
		if g.Parent != "" && g.Parent == g.ID {
			fail("menu.groups: %s is its own parent", g.ID)
		}
	}
	items := map[string]bool{}
	for i, it := range mn.Items {
		switch {
		case it.View == "":
			fail("menu.items[%d]: view is required", i)
		case items[it.View]:
			fail("menu.items: %s is placed twice", it.View)
		}
		items[it.View] = true
	}
	for i, p := range mn.Pins {
		if p.View == "" {
			fail("menu.pins[%d]: view is required", i)
		}
		if p.Icon == "" || p.Label == "" {
			fail("menu.pins[%d]: a pin needs an icon and a label", i)
		}
	}
}

func or(s, dflt string) string {
	if s == "" {
		return dflt
	}
	return s
}
