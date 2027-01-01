package plan

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/hollis-labs/manifold/inventory"
	"github.com/hollis-labs/manifold/manifest"
)

// ErrBadInput is a request that cannot become a plan (400).
var ErrBadInput = errors.New("bad plan request")

// ErrUnknownApp is a ref that names no Manifold app (404).
var ErrUnknownApp = errors.New("no such Manifold app")

// ErrNoInventory is a request before the first inventory is read (503).
var ErrNoInventory = errors.New("the inventory is still being read")

// moduleIDRe is Surface's module id rule (module.ValidID).
var moduleIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

const maxChanges = 20

func badf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrBadInput, fmt.Sprintf(format, a...))
}

// Normalize checks changes against the app and the current line and fills in what was left
// to the defaults (set_line's versions). It refuses a downgrade. For an app that has moved to
// manifold.yaml it allows set_line only, and only while a surface.yaml beside it is what the
// app's own generate step reads (generateManifest).
func Normalize(app inventory.App, line inventory.Line, changes []Change) ([]Change, error) {
	if len(changes) == 0 {
		return nil, badf("changes is empty")
	}
	if len(changes) > maxChanges {
		return nil, badf("%d changes; at most %d", len(changes), maxChanges)
	}
	if app.Kind != "" && app.Kind != inventory.KindApp {
		return nil, badf("%s is a %s, not an app", app.Key, app.Kind)
	}
	if app.HeadSHA == "" {
		return nil, badf("%s: the inventory has no head commit for %s", app.Key, app.Repo)
	}
	movedToManifold := app.Manifest == manifest.FileName
	if movedToManifold && app.SurfaceYAML == "" {
		return nil, badf("%s is described by manifold.yaml alone: plans still edit and generate from surface.yaml, and do not read manifold.yaml yet", app.Key)
	}
	present := map[string]bool{}
	for _, m := range app.Modules {
		present[m.ID] = true
	}
	seenLine, seenField := false, map[string]bool{}
	out := make([]Change, 0, len(changes))
	for i, c := range changes {
		c.Kind = strings.TrimSpace(c.Kind)
		where := fmt.Sprintf("changes[%d] (%s)", i, c.Kind)
		switch c.Kind {
		case KindSetLine:
			if seenLine {
				return nil, badf("%s: only one set_line per plan", where)
			}
			seenLine = true
			n, err := normalizeLine(app, line, c)
			if err != nil {
				return nil, badf("%s: %s", where, err)
			}
			out = append(out, n)
		case KindAddModule, KindRemoveModule:
			if movedToManifold {
				return nil, badf("%s: %s is described by manifold.yaml, which plans do not edit yet; edit its modules by hand", where, app.ID)
			}
			id := strings.TrimSpace(c.Module)
			if !moduleIDRe.MatchString(id) {
				return nil, badf("%s: module %q is not a module id (lower case letters, digits and -, starting with a letter)", where, c.Module)
			}
			if c.Kind == KindAddModule {
				if present[id] {
					return nil, badf("%s: %s already has the module %s", where, app.ID, id)
				}
				present[id] = true
			} else {
				if !present[id] {
					return nil, badf("%s: %s has no module %s", where, app.ID, id)
				}
				delete(present, id)
			}
			out = append(out, Change{Kind: c.Kind, Module: id})
		case KindSetField:
			if movedToManifold {
				return nil, badf("%s: %s is described by manifold.yaml, which plans do not edit yet; edit it by hand", where, app.ID)
			}
			f := strings.TrimSpace(c.Field)
			if f != "title" && f != "addr" {
				return nil, badf("%s: field %q: only title and addr can be set", where, c.Field)
			}
			if seenField[f] {
				return nil, badf("%s: %s is set twice", where, f)
			}
			seenField[f] = true
			v := strings.TrimSpace(c.Value)
			if v == "" || strings.ContainsAny(v, "\r\n") || len(v) > 200 {
				return nil, badf("%s: value must be one non-empty line of at most 200 characters", where)
			}
			if f == "addr" {
				if err := checkAddr(v); err != nil {
					return nil, badf("%s: %s", where, err)
				}
			}
			out = append(out, Change{Kind: KindSetField, Field: f, Value: v})
		default:
			return nil, badf("changes[%d]: unknown kind %q (set_line, add_module, remove_module, set_field)", i, c.Kind)
		}
	}
	return out, nil
}

func checkAddr(v string) error {
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		return fmt.Errorf("addr %q is not host:port: %w", v, err)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("addr %q: port %q is not 1-65535", v, port)
	}
	if strings.ContainsAny(host, " /") {
		return fmt.Errorf("addr %q: bad host", v)
	}
	return nil
}

// PreviewLine describes a possible alignment against one observed commit. It works
// with both manifest generations and grants no authority to edit or apply a plan.
// Callers that write must still go through Normalize and the normal plan checks.
func PreviewLine(app inventory.App, line inventory.Line) (Change, error) {
	if app.HeadSHA == "" || (app.Kind != "" && app.Kind != inventory.KindApp) {
		return Change{}, badf("choose an application with a known source revision")
	}
	return normalizeLine(app, line, Change{Kind: KindSetLine})
}

// normalizeLine fills set_line's defaults and refuses a downgrade of any pin.
func normalizeLine(app inventory.App, line inventory.Line, c Change) (Change, error) {
	n := Change{Kind: KindSetLine, Surface: strings.TrimSpace(c.Surface), Substrate: strings.TrimSpace(c.Substrate)}
	if n.Surface == "" {
		n.Surface = line.Surface
		if n.Surface == "" {
			return n, errors.New("the current Surface line is not known yet; name surface (vX.Y.Z)")
		}
	}
	if v, ok := parseSemver(n.Surface); !ok || len(v.pre) > 0 {
		return n, fmt.Errorf("surface %q is not a release (vX.Y.Z)", n.Surface)
	}
	for _, p := range surfacePins(app) {
		if c, ok := compareSemver(n.Surface, p.version); ok && c < 0 {
			return n, fmt.Errorf("refusing to downgrade Surface: %s pins %s, the requested version is %s", p.where, p.version, n.Surface)
		}
	}
	cur := ""
	if app.Go != nil {
		cur = app.Go.Substrate
	}
	if n.Substrate == "" && cur != "" {
		n.Substrate = line.Substrate
	}
	if n.Substrate != "" {
		if _, ok := parseSemver(n.Substrate); !ok {
			return n, fmt.Errorf("substrate %q is not a version (vX.Y.Z or a Go pseudo-version)", n.Substrate)
		}
		if cmp, ok := compareSemver(n.Substrate, cur); ok && cmp < 0 {
			if strings.TrimSpace(c.Substrate) != "" {
				return n, fmt.Errorf("refusing to downgrade Substrate: go.mod pins %s, the requested version is %s", cur, n.Substrate)
			}
			// The line's Substrate is older than what the app already pins: keep the app's.
			n.Substrate = cur
		}
	}
	if n.Substrate == cur {
		// Nothing to move: the plan, its steps and its PR title leave Substrate out.
		n.Substrate = ""
	}
	return n, nil
}

type pin struct{ where, version string }

// surfacePins are the Surface versions the app pins now, as vX.Y.Z.
func surfacePins(app inventory.App) []pin {
	var out []pin
	if app.Go != nil && app.Go.Surface != "" {
		out = append(out, pin{"go.mod", app.Go.Surface})
	}
	for _, p := range app.NPM {
		if p.Version != "" {
			out = append(out, pin{p.Package + " in " + p.File, "v" + p.Version})
		}
	}
	if app.Lock != nil && app.Lock.Ref != "" {
		out = append(out, pin{app.Lock.Path, app.Lock.Ref})
	}
	return out
}

// Describe is one line per change, for the pull request and the plan's title.
func Describe(c Change) string {
	switch c.Kind {
	case KindSetLine:
		s := "move Surface to " + c.Surface
		if c.Substrate != "" {
			s += " and Substrate to " + c.Substrate
		}
		return s
	case KindAddModule:
		return "add the module " + c.Module
	case KindRemoveModule:
		return "remove the module " + c.Module
	case KindSetField:
		return "set " + c.Field + " to " + strconv.Quote(c.Value)
	}
	return c.Kind
}

// generateManifest is the manifest a plan's edit and generate steps read: the app's
// surface.yaml, which for an app that has moved to manifold.yaml is the one kept beside it
// during the move (Normalize refuses such an app without one).
func generateManifest(app inventory.App) string {
	if app.Manifest == manifest.FileName && app.SurfaceYAML != "" {
		return app.SurfaceYAML
	}
	return app.Path
}
