package inventory

import (
	"reflect"
	"strings"
	"testing"
)

var testLine = Line{
	Surface:   "v0.27.3",
	Releases:  []string{"v0.25.0", "v0.25.1", "v0.26.0", "v0.27.0", "v0.27.1", "v0.27.2", "v0.27.3"},
	Substrate: "v0.1.1-0.20261129211305-786189ce2e4c",
}

func pinsAt(v string) (*GoPins, []NPMPin, *LockPin) {
	return &GoPins{Surface: "v" + v},
		[]NPMPin{{File: "package.json", Package: "@hollis-labs/surface-page", Spec: v, Version: v, Exact: true}},
		&LockPin{Path: "ui.lock.json", Ref: "v" + v}
}

func TestComputeDrift(t *testing.T) {
	g, n, l := pinsAt("0.27.3")
	if d := ComputeDrift(g, n, l, testLine); d.Status != DriftCurrent || d.Version != "v0.27.3" || len(d.Pins) != 3 || len(d.Notes) != 0 {
		t.Errorf("current: %+v", d)
	}

	g, n, l = pinsAt("0.27.1")
	d := ComputeDrift(g, n, l, testLine)
	if d.Status != DriftBehind || d.MinorsBehind != 0 || d.PatchesBehind != 2 || d.ReleasesBehind != 2 {
		t.Errorf("two patches behind: %+v", d)
	}

	g, n, l = pinsAt("0.25.1")
	d = ComputeDrift(g, n, l, testLine)
	if d.Status != DriftBehind || d.MinorsBehind != 2 || d.PatchesBehind != 3 || d.ReleasesBehind != 5 {
		t.Errorf("two minors behind: %+v", d)
	}

	// The Go module moved, the lock did not.
	g, n, l = pinsAt("0.27.3")
	l.Ref = "v0.27.0"
	d = ComputeDrift(g, n, l, testLine)
	if d.Status != DriftIncoherent || !strings.Contains(strings.Join(d.Notes, ";"), "v0.27.0, v0.27.3") {
		t.Errorf("incoherent: %+v", d)
	}

	// One npm package left behind.
	g, n, l = pinsAt("0.27.2")
	n = append(n, NPMPin{File: "web/package.json", Package: "@hollis-labs/surface-ui", Spec: "0.27.1", Version: "0.27.1", Exact: true})
	if d := ComputeDrift(g, n, l, testLine); d.Status != DriftIncoherent {
		t.Errorf("one npm package behind: %+v", d)
	}

	// A caret range is noted but does not by itself make the app incoherent.
	g, n, l = pinsAt("0.27.3")
	n[0].Spec, n[0].Exact = "^0.27.3", false
	d = ComputeDrift(g, n, l, testLine)
	if d.Status != DriftCurrent || len(d.Notes) != 1 || !strings.Contains(d.Notes[0], "not an exact pin") {
		t.Errorf("caret: %+v", d)
	}

	// A spec that names no version disagrees with every other pin.
	g, n, l = pinsAt("0.27.3")
	n[0].Spec, n[0].Version = "workspace:*", ""
	if d := ComputeDrift(g, n, l, testLine); d.Status != DriftIncoherent {
		t.Errorf("workspace spec: %+v", d)
	}

	// Only a Go pin: still a drift, from that alone.
	if d := ComputeDrift(&GoPins{Surface: "v0.27.0"}, nil, nil, testLine); d.Status != DriftBehind || d.ReleasesBehind != 3 {
		t.Errorf("go only: %+v", d)
	}

	// A pseudo-version after the newest release is current but noted; before it, behind.
	if d := ComputeDrift(&GoPins{Surface: "v0.27.4-0.20261130000000-abcdefabcdef"}, nil, nil, testLine); d.Status != DriftCurrent || len(d.Notes) != 1 {
		t.Errorf("pseudo after: %+v", d)
	}
	if d := ComputeDrift(&GoPins{Surface: "v0.27.3-0.20261129000000-abcdefabcdef"}, nil, nil, testLine); d.Status != DriftBehind {
		t.Errorf("pseudo before: %+v", d)
	}

	// A replaced Surface module is noted.
	if d := ComputeDrift(&GoPins{Surface: "v0.27.3", Replaced: []string{surfaceGoModule}}, nil, nil, testLine); d.Status != DriftCurrent || len(d.Notes) != 1 {
		t.Errorf("replaced: %+v", d)
	}

	// No pins, or no line.
	if d := ComputeDrift(nil, nil, nil, testLine); d.Status != DriftUnknown || d.Pins == nil {
		t.Errorf("no pins: %+v", d)
	}
	g, n, l = pinsAt("0.27.3")
	if d := ComputeDrift(g, n, l, Line{}); d.Status != DriftUnknown {
		t.Errorf("no line: %+v", d)
	}
}

func TestComputeSubstrate(t *testing.T) {
	for _, c := range []struct {
		g    *GoPins
		line Line
		want string
	}{
		{&GoPins{Substrate: testLine.Substrate}, testLine, "matches"},
		{&GoPins{Substrate: "v0.1.1-0.20261119145946-6a4bb696c942"}, testLine, "differs"},
		{&GoPins{}, testLine, "absent"},
		{nil, testLine, "absent"},
		{&GoPins{Substrate: "v0.1.0"}, Line{}, "unknown"},
	} {
		if got := ComputeSubstrate(c.g, c.line); got.Status != c.want {
			t.Errorf("%+v: got %+v, want %s", c.g, got, c.want)
		}
	}
}

func TestVersions(t *testing.T) {
	for s, want := range map[string]string{
		"v0.27.3": "v0.27.3", "0.27.3": "v0.27.3", "v1.2.3+meta": "v1.2.3", "v0.26.0-rc.1": "v0.26.0-rc.1",
		"v0.27": "", "v01.2.3": "", "": "", "latest": "", "v1.2.3-": "",
	} {
		if got := canonical(s); got != want {
			t.Errorf("canonical(%q) = %q, want %q", s, got, want)
		}
	}
	list := []string{"v0.9.0", "v0.10.0", "v0.26.0-rc.1", "v0.27.3", "v0.27.10", "v0.27.2", "junk", "v0.27.3"}
	if got := newestRelease(list); got != "v0.27.10" {
		t.Errorf("newest: %s", got)
	}
	if got, want := sortedReleases(list), []string{"v0.9.0", "v0.10.0", "v0.27.2", "v0.27.3", "v0.27.10"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sorted: %v", got)
	}
	a, _ := parseVersion("v0.26.0-rc.1")
	b, _ := parseVersion("v0.26.0")
	if a.cmp(b) >= 0 || b.cmp(a) <= 0 {
		t.Error("a prerelease must sort before its release")
	}
}
