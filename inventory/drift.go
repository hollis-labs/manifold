package inventory

import (
	"fmt"
	"sort"
)

// ComputeDrift compares an app's Surface pins (the Go module, every @hollis-labs/surface-*
// package and the ui.lock.json ref) with the current line.
//
//   - unknown: no pin names a version, or the line's newest release is not known;
//   - incoherent: the pins name more than one version (or one is a pseudo-version or a range
//     that the others are not);
//   - current: every pin is the newest release (or newer);
//   - behind: every pin agrees on an older release.
func ComputeDrift(goPins *GoPins, npm []NPMPin, lock *LockPin, line Line) Drift {
	d := Drift{Latest: line.Surface, Pins: []PinSource{}}
	if goPins != nil && goPins.Surface != "" {
		d.Pins = append(d.Pins, PinSource{Where: "go", Version: canonicalOr(goPins.Surface), Exact: true})
		if contains(goPins.Replaced, surfaceGoModule) {
			d.Notes = append(d.Notes, "go.mod replaces "+surfaceGoModule+": the build does not use the pinned version")
		}
	}
	for _, p := range npm {
		ps := PinSource{Where: fmt.Sprintf("npm %s (%s)", p.Package, p.File), Version: canonicalOr(p.Version), Exact: p.Exact}
		if p.Version == "" {
			ps.Version = p.Spec
			d.Notes = append(d.Notes, fmt.Sprintf("%s in %s is %q, not a version", p.Package, p.File, p.Spec))
		} else if !p.Exact {
			d.Notes = append(d.Notes, fmt.Sprintf("%s in %s is %q, not an exact pin", p.Package, p.File, p.Spec))
		}
		d.Pins = append(d.Pins, ps)
	}
	if lock != nil && lock.Ref != "" {
		d.Pins = append(d.Pins, PinSource{Where: "lock", Version: canonicalOr(lock.Ref), Exact: true})
	}

	versions := map[string]bool{}
	for _, p := range d.Pins {
		versions[p.Version] = true
	}
	switch {
	case len(d.Pins) == 0:
		d.Status = DriftUnknown
		d.Notes = append(d.Notes, "no Surface pin found (go.mod, package.json, ui.lock.json)")
		return d
	case len(versions) > 1:
		d.Status = DriftIncoherent
		d.Notes = append(d.Notes, "pins disagree: "+joinKeys(versions))
		return d
	}
	d.Version = d.Pins[0].Version
	have, ok := parseVersion(d.Version)
	if !ok {
		d.Status = DriftUnknown
		d.Notes = append(d.Notes, fmt.Sprintf("%q is not a version", d.Version))
		return d
	}
	latest, ok := parseVersion(line.Surface)
	if !ok {
		d.Status = DriftUnknown
		d.Notes = append(d.Notes, "the current Surface release is not known")
		return d
	}
	if !have.release() {
		// A pseudo-version or prerelease: not a release, so it cannot be "current".
		d.Status = DriftBehind
		if have.cmp(latest) > 0 {
			d.Status = DriftCurrent
		}
		d.Notes = append(d.Notes, d.Version+" is not a release")
	} else if have.cmp(latest) >= 0 {
		d.Status = DriftCurrent
	} else {
		d.Status = DriftBehind
	}
	if d.Status == DriftBehind {
		if have.Major == latest.Major {
			d.MinorsBehind = latest.Minor - have.Minor
		}
		if have.Major == latest.Major && have.Minor == latest.Minor {
			d.PatchesBehind = latest.Patch - have.Patch
		} else {
			d.PatchesBehind = latest.Patch
		}
		for _, r := range line.Releases {
			rv, ok := parseVersion(r)
			if ok && rv.cmp(have) > 0 && rv.cmp(latest) <= 0 {
				d.ReleasesBehind++
			}
		}
	}
	return d
}

// ComputeSubstrate compares the app's Substrate requirement with the line's.
func ComputeSubstrate(goPins *GoPins, line Line) SubstrateFit {
	f := SubstrateFit{Line: line.Substrate}
	switch {
	case goPins == nil || goPins.Substrate == "":
		f.Status = "absent"
	case line.Substrate == "":
		f.App, f.Status = goPins.Substrate, "unknown"
	case goPins.Substrate == line.Substrate:
		f.App, f.Status = goPins.Substrate, "matches"
	default:
		f.App, f.Status = goPins.Substrate, "differs"
	}
	return f
}

// canonicalOr is s as "vX.Y.Z", or s itself when it is not a version.
func canonicalOr(s string) string {
	if c := canonical(s); c != "" {
		return c
	}
	return s
}

func joinKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += ", "
		}
		out += k
	}
	return out
}
