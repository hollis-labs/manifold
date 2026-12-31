package conformance

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hollis-labs/manifold/inventory"
)

// skippedDirs are path segments whose package.json files are not the app's (as the inventory).
var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "testdata": true}

func skippedPath(p string) bool {
	if strings.Contains("/"+p, "/scaffolding/presets/") {
		return true
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if skippedDirs[seg] {
			return true
		}
	}
	return false
}

// checkPins is pins.exact: the Go module, every @hollis-labs/surface-* package and the
// ui.lock.json ref name one Surface version, each exactly. It is the inventory's drift logic
// (inventory.ComputeDrift) without the current line: whether the app is behind is the drift
// column's business, not its shape's.
func (c *checker) checkPins() {
	var goPins *inventory.GoPins
	var npm []inventory.NPMPin
	var lock *inventory.LockPin
	if p := c.nearest("go.mod"); p != "" {
		if raw, err := c.repo.Read(c.ctx, p); err == nil {
			if g, err := inventory.ParseGoMod(raw); err == nil {
				goPins = &g
			}
		}
	}
	for _, p := range c.list {
		if path.Base(p) != "package.json" || skippedPath(p) {
			continue
		}
		raw, err := c.repo.Read(c.ctx, p)
		if err != nil {
			c.add(CheckPins, Warn, "cannot read %s: %v", p, err)
			continue
		}
		pins, err := inventory.ParsePackageJSON(p, raw)
		if err != nil {
			c.add(CheckPins, Warn, "%v", err)
			continue
		}
		npm = append(npm, pins...)
	}
	if p := c.nearest("ui.lock.json"); p != "" {
		if raw, err := c.repo.Read(c.ctx, p); err == nil {
			if l, err := inventory.ParseUILock(p, raw); err == nil {
				lock = &l
			}
		}
	}
	d := inventory.ComputeDrift(goPins, npm, lock, inventory.Line{})
	bad := 0
	for _, p := range npm {
		switch {
		case p.Version == "":
			bad++
			c.add(CheckPins, Error, "%s in %s is %q, not a version: pin it exactly", p.Package, p.File, p.Spec)
		case !p.Exact:
			bad++
			c.add(CheckPins, Error, "%s in %s is %q, a range: pin it exactly (%s)", p.Package, p.File, p.Spec, p.Version)
		}
	}
	if goPins != nil && containsStr(goPins.Replaced, "github.com/hollis-labs/surface") {
		bad++
		c.add(CheckPins, Warn, "go.mod replaces github.com/hollis-labs/surface: the build does not use the pinned version")
	}
	switch {
	case len(d.Pins) == 0:
		bad++
		c.add(CheckPins, Warn, "no Surface pin found (go.mod, package.json, ui.lock.json)")
	case d.Status == inventory.DriftIncoherent:
		bad++
		c.add(CheckPins, Error, "the pins are not on one Surface version: %s", pinList(d.Pins))
	case len(d.Pins) > 0 && strings.Contains(strings.TrimPrefix(d.Pins[0].Version, "v"), "-"):
		bad++
		c.add(CheckPins, Warn, "every pin is %s, which is not a release", d.Pins[0].Version)
	}
	if bad == 0 {
		c.add(CheckPins, OK, "every Surface pin is exactly %s (%s)", d.Pins[0].Version, plural(len(d.Pins), "pin"))
	}
}

// pinList is "go v0.28.3-…, npm surface-page (package.json) 0.28.1, lock v0.28.1", grouped by version.
func pinList(pins []inventory.PinSource) string {
	by := map[string][]string{}
	for _, p := range pins {
		where := strings.Replace(p.Where, "@hollis-labs/", "", 1)
		by[p.Version] = append(by[p.Version], where)
	}
	versions := make([]string, 0, len(by))
	for v := range by {
		versions = append(versions, v)
	}
	sort.Strings(versions)
	parts := make([]string, len(versions))
	for i, v := range versions {
		parts[i] = fmt.Sprintf("%s in %s", v, strings.Join(by[v], ", "))
	}
	return strings.Join(parts, "; ")
}

// deployFile is what deploy.stores reads of deploy.yaml.
type deployFile struct {
	Schema  string `yaml:"schema"`
	Targets []struct {
		ID        string `yaml:"id"`
		Preflight []struct {
			Kind string `yaml:"kind"`
			DB   string `yaml:"db"`
		} `yaml:"preflight"`
	} `yaml:"targets"`
}

// CoreStores are the stores Surface's core keeps in every app's data directory, besides the
// modules': surface.db (desk, settings), and the embedded agent's chat.db (the conversation
// store) and agents/<app>/nanite.db (its Nanite state; the agent is named for the app). The
// agent's two are written only once a model is configured, which the repository cannot show,
// so they are always expected: fleet-install skips a file that is missing.
func CoreStores(app string) []string {
	return []string{"surface.db", "chat.db", "agents/" + app + "/nanite.db"}
}

// checkDeploy is deploy.stores: with a deploy.yaml, every target backs up Surface's core
// stores (CoreStores) and every module store, <data>/modules/<id>/<id>.db, in a sqlite_backup
// preflight. A module's store is known from its manifest (Surface's from the catalog, the
// app's own from its Go source), or by a heuristic when its manifest cannot be read; the
// message says which.
func (c *checker) checkDeploy() {
	p := c.nearest("deploy.yaml")
	if c.catalogIncomplete {
		c.add(CheckDeployStores, Warn, "incomplete backup coverage: %s; shared module stores are unknown", c.stopped)
	}
	if p == "" {
		if !c.catalogIncomplete {
			c.add(CheckDeployStores, OK, "no deploy.yaml")
		}
		return
	}
	raw, err := c.repo.Read(c.ctx, p)
	if err != nil {
		c.add(CheckDeployStores, Error, "cannot read %s: %v", p, err)
		return
	}
	var d deployFile
	if err := yaml.Unmarshal(raw, &d); err != nil {
		c.add(CheckDeployStores, Error, "%s: %v", p, err)
		return
	}
	stores := CoreStores(c.m.App)
	var how []string
	for _, r := range c.mods {
		if r.Store {
			stores = append(stores, "modules/"+r.Ref.ID+"/"+r.Ref.ID+".db")
		}
		how = append(how, r.Ref.ID+" from "+r.StoreHow)
	}
	src := "Surface core's surface.db, and its agent's chat.db and agents/" + c.m.App + "/nanite.db; " +
		"module stores from their selected source manifests"
	if len(how) > 0 {
		src += "; " + strings.Join(how, "; ")
	}
	if len(d.Targets) == 0 {
		c.add(CheckDeployStores, Warn, "%s has no targets", p)
		return
	}
	bad := 0
	for _, t := range d.Targets {
		var dbs []string
		for _, pf := range t.Preflight {
			if pf.Kind == "sqlite_backup" && pf.DB != "" {
				dbs = append(dbs, strings.ReplaceAll(pf.DB, "\\", "/"))
			}
		}
		for _, s := range stores {
			if !backedUp(dbs, s) {
				bad++
				c.add(CheckDeployStores, Error, "%s: target %s does not back up %s (no sqlite_backup preflight for it; %s)", p, t.ID, s, src)
			}
		}
	}
	for _, r := range c.mods {
		if r.Source == sourceExternal {
			bad++
			c.add(CheckDeployStores, Warn, "module %s is external: whether it has a store is unknown", r.Ref.ID)
		}
	}
	if bad == 0 && !c.catalogIncomplete {
		c.add(CheckDeployStores, OK, "every target of %s backs up %s (%s)", p, strings.Join(stores, ", "), src)
	}
}

// backedUp reports whether one of the backed-up paths is the store: it ends with /<store>
// (surface.db, chat.db, agents/<app>/nanite.db or modules/<id>/<id>.db), and a store at the
// top of the data directory is not one under modules/ or agents/.
func backedUp(dbs []string, store string) bool {
	for _, db := range dbs {
		if db == store || strings.HasSuffix(db, "/"+store) {
			// Include the first component of a relative backup path.
			full := "/" + db
			if !strings.Contains(store, "/") && (strings.Contains(full, "/modules/") || strings.Contains(full, "/agents/")) {
				continue
			}
			return true
		}
	}
	return false
}
