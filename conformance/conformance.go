// Package conformance is `manifold check`: whether a Manifold app has the shape the app process
// says it should. Each check has an id, and each problem it finds is an error or a warning:
//
//   - manifest.present: the repository has a manifest (cmd/<app>/manifold.yaml, or surface.yaml).
//   - manifest.file: the app is described by manifold.yaml; a surface.yaml-only app warns.
//   - manifest.valid: the manifest parses strictly, and its module set expands.
//   - modules.reasons: `core: none` and every `remove:` entry carry a reason.
//   - auth.reason: auth is identity, or `off` with a reason.
//   - modules.resolve: every module is the app's own modules/<id> or one of Surface's.
//   - views.known: every module's views can be read (a warning names a module whose cannot).
//   - views.exist: home, every menu item and pin, and every dev_only view is one of the app's views.
//   - web.entry: an app module's view is modules/<id>/web/index.tsx; an explicit web: warns.
//   - generated.current: generating again writes the files committed (on disk only).
//   - pins.exact: the Go module, every @hollis-labs/surface-* package and the ui.lock.json ref
//     are exact pins of one Surface version.
//   - deploy.stores: with a deploy.yaml, every target backs up surface.db and every module
//     store (<data>/modules/<id>/<id>.db) in a sqlite_backup preflight.
//   - kinds.core: every core module in the set declares at least one item kind
//     (Manifest.Kinds); a warning until the module move lands.
//
// The checks read a repository through Repo, so the same code runs on a checkout (the CLI, CI)
// and on files read over the GitHub API (the App Manager's inventory). Only generated.current
// needs a checkout and the Go toolchain.
package conformance

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/inventory"
	"github.com/hollis-labs/manifold/manifest"
)

// Check ids, in the order they run.
const (
	CheckManifestPresent = "manifest.present"
	CheckManifestFile    = "manifest.file"
	CheckManifestValid   = "manifest.valid"
	CheckModulesReasons  = "modules.reasons"
	CheckAuthReason      = "auth.reason"
	CheckModulesResolve  = "modules.resolve"
	CheckViewsKnown      = "views.known"
	CheckViewsExist      = "views.exist"
	CheckWebEntry        = "web.entry"
	CheckGenerated       = "generated.current"
	CheckPins            = "pins.exact"
	CheckDeployStores    = "deploy.stores"
	CheckKinds           = "kinds.core"
)

// Checks are every check id, in order.
var Checks = []string{
	CheckManifestPresent, CheckManifestFile, CheckManifestValid, CheckModulesReasons, CheckAuthReason,
	CheckModulesResolve, CheckViewsKnown, CheckViewsExist, CheckWebEntry, CheckGenerated, CheckPins,
	CheckDeployStores, CheckKinds,
}

// Severities of a result.
const (
	OK    = "ok"
	Warn  = "warn"
	Error = "error"
)

// Result is what one check says: ok, or one problem it found (a check can find several).
type Result struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// Report is one app's conformance.
type Report struct {
	// Manifest is the manifest's path in the repository ("" when there is none).
	Manifest string `json:"manifest"`
	App      string `json:"app,omitempty"`
	// Status is the worst result, or incomplete when the catalog is unavailable and no error was found.
	Status  string             `json:"status"`
	Results []Result           `json:"results"`
	NotRun  []inventory.NotRun `json:"not_run,omitempty"`
	// Notes are what the developer should know that is not a problem of this app (a core module
	// not available yet).
	Notes []string `json:"notes,omitempty"`
}

// Counts are the errors and warnings in the report.
func (r *Report) Counts() (errs, warns int) {
	for _, x := range r.Results {
		switch x.Severity {
		case Error:
			errs++
		case Warn:
			warns++
		}
	}
	return errs, warns
}

// Shape is the report as the inventory keeps it.
func (r *Report) Shape() *inventory.Shape {
	s := &inventory.Shape{Status: r.Status, Findings: []inventory.Finding{}, Passed: []string{}, NotRun: r.NotRun}
	failed := map[string]bool{}
	for _, x := range r.Results {
		if x.Severity != OK {
			s.Findings = append(s.Findings, inventory.Finding{ID: x.ID, Severity: x.Severity, Message: x.Message})
			failed[x.ID] = true
		}
	}
	for _, x := range r.Results {
		if x.Severity == OK && !failed[x.ID] && !containsStr(s.Passed, x.ID) {
			s.Passed = append(s.Passed, x.ID)
		}
	}
	return s
}

// Repo is a repository's files: every path (slash-separated, relative to its root) and a
// reader for one.
type Repo interface {
	Paths() []string
	Read(ctx context.Context, p string) ([]byte, error)
}

// Options are how Check runs.
type Options struct {
	// CoreViews supplies already inspected SDK IDs (e.g. fixtures). Nil reads the app-selected SDK.
	CoreViews []string
	// Engine defaults to the app-selected generator for disk checks.
	Engine manifest.Engine
	// ModuleDir resolves explicit sources from the app graph (nil = manifest.GoListDir).
	ModuleDir manifest.GoModuleDir
	// Modules are the legacy Surface catalog; explicit sources use their app-selected catalogs.
	// SurfaceVersion is the version of this legacy catalog.
	Modules        []catalog.Module
	SurfaceVersion string
	// Core is Manifold's core set (nil = manifest.DefaultCore()).
	Core *manifest.CoreSet
	// Generate runs generated.current on the repository on disk at Dir. Without it the check
	// is reported as not run, with NotRunWhy.
	Generate  bool
	Dir       string
	NotRunWhy string
	// SkipSubstrate leaves `substrate generate` out of generated.current (tests).
	SkipSubstrate bool
}

func (o Options) withDefaults() Options {
	if o.ModuleDir == nil {
		o.ModuleDir = manifest.CachedGoListDir()
	}
	if o.Core == nil {
		c := manifest.DefaultCore()
		o.Core = &c
	}
	if o.NotRunWhy == "" {
		o.NotRunWhy = "needs the repository on disk and the Go toolchain: `manifold check` in a checkout (CI) runs it"
	}
	return o
}

// Missing is the report for a repository with no manifest: manifest.present fails.
func Missing(why string) *Report {
	r := &Report{Status: Error, Results: []Result{{ID: CheckManifestPresent, Severity: Error,
		Message: "no app manifest: " + why + ". Every Manifold app is described by cmd/<app>/manifold.yaml"}}}
	return r
}

// checker is one run of Check.
type checker struct {
	ctx      context.Context
	repo     Repo
	opts     Options
	paths    map[string]bool
	list     []string
	manPath  string
	manDir   string
	goRoot   string // the directory of the nearest go.mod at or above the manifest ("." for the root)
	modPath  string // its module path
	m        *manifest.Manifest
	legacy   bool
	mods     []*resolved
	results  []Result
	notRun   []inventory.NotRun
	notes    []string
	stopped  string // why the checks after the manifest were not run
	surfaceV string

	// Local modules can still be checked when the selected shared catalog cannot be read.
	catalogIncomplete bool
}

func (c *checker) add(id, sev, format string, a ...any) {
	c.results = append(c.results, Result{ID: id, Severity: sev, Message: fmt.Sprintf(format, a...)})
}

// Check runs every check on the app whose manifest is at manifestPath in repo.
func Check(ctx context.Context, repo Repo, manifestPath string, opts Options) *Report {
	opts = opts.withDefaults()
	c := &checker{ctx: ctx, repo: repo, opts: opts, paths: map[string]bool{}, manPath: manifestPath,
		manDir: path.Dir(manifestPath), surfaceV: opts.SurfaceVersion}
	c.list = append(c.list, repo.Paths()...)
	sort.Strings(c.list)
	for _, p := range c.list {
		c.paths[p] = true
	}
	c.add(CheckManifestPresent, OK, "%s", manifestPath)
	c.run()
	order := map[string]int{}
	for i, id := range Checks {
		order[id] = i
	}
	sort.SliceStable(c.results, func(i, j int) bool { return order[c.results[i].ID] < order[c.results[j].ID] })
	rep := &Report{Manifest: manifestPath, Results: c.results, NotRun: c.notRun, Notes: c.notes}
	if c.m != nil {
		rep.App = c.m.App
	}
	rep.Status = OK
	if c.catalogIncomplete {
		rep.Status = inventory.ShapeIncomplete
	}
	for _, r := range rep.Results {
		switch {
		case r.Severity == Error:
			rep.Status = Error
		case r.Severity == Warn && rep.Status == OK:
			rep.Status = Warn
		}
	}
	return rep
}

func (c *checker) run() {
	if !c.loadManifest() {
		for _, id := range Checks[3:] {
			if id == CheckModulesReasons || id == CheckAuthReason {
				continue // reported by loadManifest when the manifest decodes
			}
			c.notRun = append(c.notRun, inventory.NotRun{ID: id, Why: c.stopped})
		}
		return
	}
	c.findGoModule()
	if !c.expandAndResolve() {
		for _, id := range []string{CheckViewsKnown, CheckViewsExist, CheckWebEntry, CheckGenerated, CheckDeployStores, CheckKinds} {
			if id == CheckDeployStores && c.catalogIncomplete {
				c.checkDeploy()
				continue
			}
			c.notRun = append(c.notRun, inventory.NotRun{ID: id, Why: c.stopped})
		}
		c.checkPins()
		return
	}
	c.checkViews()
	c.checkWeb()
	if c.opts.Generate {
		c.checkGenerated()
	} else {
		c.notRun = append(c.notRun, inventory.NotRun{ID: CheckGenerated, Why: c.opts.NotRunWhy})
	}
	c.checkPins()
	c.checkDeploy()
	c.checkKinds()
}

// loadManifest reads and decodes the manifest: manifest.file, manifest.valid, modules.reasons
// and auth.reason. It is false when the manifest cannot be read as one.
func (c *checker) loadManifest() bool {
	raw, err := c.repo.Read(c.ctx, c.manPath)
	if err != nil {
		c.add(CheckManifestValid, Error, "cannot read %s: %v", c.manPath, err)
		c.stopped = "the manifest could not be read"
		return false
	}
	base := path.Base(c.manPath)
	if base == manifest.LegacyFileName {
		c.legacy = true
		c.add(CheckManifestFile, Warn, "described by surface.yaml only: move to manifold.yaml beside it (surface.yaml is deprecated)")
		m, err := manifest.ParseSurfaceYAML(raw)
		if err != nil {
			c.add(CheckManifestValid, Error, "%v", err)
			c.stopped = "the manifest is not valid"
			return false
		}
		c.m = m
		c.add(CheckModulesReasons, OK, "surface.yaml lists every module itself (read as core: none)")
		c.authOK()
		return true
	}
	beside := path.Join(c.manDir, manifest.LegacyFileName)
	if c.paths[beside] {
		c.add(CheckManifestFile, OK, "manifold.yaml (surface.yaml beside it is still read by tools that have not moved)")
	} else {
		c.add(CheckManifestFile, OK, "manifold.yaml")
	}
	m, err := manifest.Decode(raw)
	if err != nil {
		c.add(CheckManifestValid, Error, "%v", err)
		c.stopped = "the manifest does not parse"
		return false
	}
	c.m = m
	var invalid, auth, mods []string
	for _, p := range manifest.Problems(m.Validate()) {
		var re *manifest.ReasonError
		switch {
		case errors.As(p, &re) && re.Field == "auth":
			auth = append(auth, re.Msg)
		case errors.As(p, &re):
			mods = append(mods, re.Msg)
		default:
			invalid = append(invalid, p.Error())
		}
	}
	for _, e := range invalid {
		c.add(CheckManifestValid, Error, "%s", e)
	}
	for _, e := range mods {
		c.add(CheckModulesReasons, Error, "%s", e)
	}
	if len(mods) == 0 {
		switch {
		case m.Modules.Core == manifest.CoreNone && len(m.Modules.Remove) > 0:
			c.add(CheckModulesReasons, OK, "core: none (%s) and %d removals, each with a reason", m.Modules.Reason, len(m.Modules.Remove))
		case m.Modules.Core == manifest.CoreNone:
			c.add(CheckModulesReasons, OK, "core: none, because %q", m.Modules.Reason)
		case len(m.Modules.Remove) > 0:
			c.add(CheckModulesReasons, OK, "%d removals from the core set, each with a reason", len(m.Modules.Remove))
		default:
			c.add(CheckModulesReasons, OK, "the core set, nothing removed")
		}
	}
	for _, e := range auth {
		c.add(CheckAuthReason, Error, "%s", e)
	}
	if len(auth) == 0 {
		c.authOK()
	}
	if len(invalid) > 0 {
		c.stopped = "the manifest is not valid"
		return false
	}
	return true
}

func (c *checker) authOK() {
	switch c.m.Auth {
	case manifest.AuthIdentity:
		c.add(CheckAuthReason, OK, "auth: identity")
	case manifest.AuthOff:
		c.add(CheckAuthReason, OK, "auth: off, because %q", c.m.Reason)
	default:
		c.add(CheckAuthReason, OK, "auth not set: the default (%s) until accounts become the default", manifest.DefaultAuth)
	}
}

// findGoModule finds the go.mod at or above the manifest: the app's module root and path.
func (c *checker) findGoModule() {
	dir := c.manDir
	for {
		p := path.Join(dir, "go.mod")
		if c.paths[p] {
			c.goRoot = dir
			if raw, err := c.repo.Read(c.ctx, p); err == nil {
				if g, err := inventory.ParseGoMod(raw); err == nil {
					c.modPath = g.Module
				}
			}
			return
		}
		if dir == "." || dir == "/" || dir == "" {
			c.goRoot = "."
			return
		}
		dir = path.Dir(dir)
	}
}

// nearest is the file named name in the manifest's directory or the closest above it.
func (c *checker) nearest(name string) string {
	dir := c.manDir
	for {
		p := path.Join(dir, name)
		if c.paths[p] {
			return p
		}
		if dir == "." || dir == "/" || dir == "" {
			return ""
		}
		dir = path.Dir(dir)
	}
}

func containsStr(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func joinQuoted(ss []string) string {
	return strings.Join(ss, ", ")
}
