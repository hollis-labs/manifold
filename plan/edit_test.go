package plan

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/hollis-labs/manifold/inventory"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Every edit keeps the comments, the blank lines, the quoting and the order of keys: the
// only lines that differ are the ones the change is about.
func TestManifestEditsKeepComments(t *testing.T) {
	raw := readTestdata(t, "surface.yaml")
	cases := []struct {
		name    string
		changes []Change
		want    string
	}{
		{
			name:    "set title keeps its line comment",
			changes: []Change{{Kind: KindSetField, Field: "title", Value: "Desk (plan test)"}},
			want:    strings.Replace(string(raw), "title: Desk   # shown in the title bar", "title: Desk (plan test)   # shown in the title bar", 1),
		},
		{
			name:    "set addr re-quotes as needed",
			changes: []Change{{Kind: KindSetField, Field: "addr", Value: "127.0.0.1:8301"}},
			want:    strings.Replace(string(raw), `addr: "127.0.0.1:8300"`, `addr: 127.0.0.1:8301`, 1),
		},
		{
			name:    "add a module after the last item, in the file's style",
			changes: []Change{{Kind: KindAddModule, Module: "drafts"}},
			want:    strings.Replace(string(raw), "  - files # files on disk\n", "  - files # files on disk\n  - drafts\n", 1),
		},
		{
			name:    "remove a mapping item",
			changes: []Change{{Kind: KindRemoveModule, Module: "notes"}},
			want:    strings.Replace(string(raw), "  - id: notes\n    import: github.com/hollis-labs/surface/modules/notes\n", "", 1),
		},
		{
			name:    "remove a plain item with a comment above it",
			changes: []Change{{Kind: KindRemoveModule, Module: "desk"}},
			want:    strings.Replace(string(raw), "  - desk\n", "", 1),
		},
		{
			name: "several at once",
			changes: []Change{
				{Kind: KindSetField, Field: "title", Value: "Desk: two"},
				{Kind: KindRemoveModule, Module: "files"},
				{Kind: KindAddModule, Module: "drafts"},
			},
			want: strings.NewReplacer(
				"title: Desk   # shown", `title: 'Desk: two'   # shown`,
				"  - files # files on disk\n", "  - drafts\n",
			).Replace(string(raw)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := editManifest(raw, tc.changes)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			if !strings.Contains(string(got), "# Where it listens.") || !strings.Contains(string(got), "# The end.") {
				t.Error("a comment was lost")
			}
		})
	}
}

func TestManifestEditShapes(t *testing.T) {
	cases := []struct{ in, want string }{
		// No title: it goes after app:.
		{"app: x\nmodules:\n  - a\n", "app: x\ntitle: T\nmodules:\n  - a\n"},
		// An empty flow list becomes a block list.
		{"app: x\ntitle: T\nmodules: [] # none yet\n", "app: x\ntitle: T\nmodules: # none yet\n  - b\n"},
		// A flow list stays one.
		{"app: x\ntitle: T\nmodules: [a]\n", "app: x\ntitle: T\nmodules: [a, b]\n"},
		// Unindented items stay unindented.
		{"app: x\ntitle: T\nmodules:\n- a\n", "app: x\ntitle: T\nmodules:\n- a\n- b\n"},
	}
	for _, tc := range cases {
		var changes []Change
		if !strings.Contains(tc.in, "title:") {
			changes = []Change{{Kind: KindSetField, Field: "title", Value: "T"}}
		} else {
			changes = []Change{{Kind: KindAddModule, Module: "b"}}
		}
		got, _, err := editManifest([]byte(tc.in), changes)
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("%q: got %q want %q", tc.in, got, tc.want)
		}
	}
	// Removing the last module leaves an empty list.
	got, _, err := editManifest([]byte("app: x\nmodules:\n  - a\n"), []Change{{Kind: KindRemoveModule, Module: "a"}})
	if err != nil || string(got) != "app: x\nmodules: []\n" {
		t.Errorf("remove the last: %q %v", got, err)
	}
	// A block scalar title is not guessed at.
	if _, _, err := editManifest([]byte("app: x\ntitle: |\n  long\nmodules: [a]\n"), []Change{{Kind: KindSetField, Field: "title", Value: "T"}}); err == nil {
		t.Error("a block scalar was edited")
	}
}

func TestNPMAndLockEdits(t *testing.T) {
	raw := readTestdata(t, "repo/package.json")
	out, moved, err := setNPMPins(raw, "0.27.3")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		`"@hollis-labs/surface-page": "^0.27.0"`, `"@hollis-labs/surface-page": "0.27.3"`,
		`"@hollis-labs/surface-ui": "0.27.0"`, `"@hollis-labs/surface-ui": "0.27.3"`,
	).Replace(string(raw))
	if string(out) != want {
		t.Errorf("package.json:\n%s", out)
	}
	// The peer dependency is a range on purpose and stays one.
	if !strings.Contains(string(out), `"@hollis-labs/surface-cards": "^0.27.0"`) || len(moved) != 2 {
		t.Errorf("moved %v", moved)
	}
	pins, _ := inventory.ParsePackageJSON("package.json", out)
	for _, p := range pins {
		if !p.Exact || p.Version != "0.27.3" {
			t.Errorf("pin %+v", p)
		}
	}
	// "workspace:*" and tags are left alone.
	ws := []byte(`{"dependencies":{"@hollis-labs/surface-page":"workspace:*","@hollis-labs/surface-ui":"latest"}}`)
	if out, moved, err := setNPMPins(ws, "0.27.3"); err != nil || string(out) != string(ws) || len(moved) != 0 {
		t.Errorf("workspace spec: %s %v %v", out, moved, err)
	}

	lock := readTestdata(t, "repo/ui.lock.json")
	out, old, err := setLockRef(lock, "v0.27.3")
	if err != nil || old != "v0.27.0" {
		t.Fatalf("lock: %q %v", old, err)
	}
	if string(out) != strings.Replace(string(lock), `"ref": "v0.27.0"`, `"ref": "v0.27.3"`, 1) {
		t.Errorf("lock:\n%s", out)
	}
}

func testApp(sha string) inventory.App {
	return inventory.App{
		ID: "desk", Key: "acme/desk:cmd/desk/surface.yaml", Kind: inventory.KindApp, Repo: "acme/desk",
		DefaultBranch: "main", HeadSHA: sha, Path: "cmd/desk/surface.yaml",
		Modules: []inventory.Module{{ID: "desk", Source: "local"}},
		Go:      &inventory.GoPins{Path: "go.mod", Module: "example.com/desk", Surface: "v0.27.0", Substrate: "v0.1.1-0.20261129211305-786189ce2e4c"},
		NPM: []inventory.NPMPin{
			{File: "package.json", Package: "@hollis-labs/surface-page", Spec: "^0.27.0", Version: "0.27.0"},
			{File: "package.json", Package: "@hollis-labs/surface-ui", Spec: "0.27.0", Version: "0.27.0", Exact: true, Dev: true},
		},
		Lock: &inventory.LockPin{Path: "ui.lock.json", Ref: "v0.27.0"},
	}
}

var testLine = inventory.Line{Surface: "v0.27.3", Substrate: "v0.1.1-0.20261129211305-786189ce2e4c"}

func TestNormalize(t *testing.T) {
	app := testApp("abc")
	got, err := Normalize(app, testLine, []Change{{Kind: "set_line"}, {Kind: "add_module", Module: "notes"}})
	if err != nil {
		t.Fatal(err)
	}
	// The app already pins the line's Substrate: nothing to move, so it is left out.
	if got[0].Surface != "v0.27.3" || got[0].Substrate != "" {
		t.Errorf("defaults: %+v", got[0])
	}

	bad := []struct {
		changes []Change
		want    string
	}{
		{nil, "changes is empty"},
		{[]Change{{Kind: "rename"}}, "unknown kind"},
		{[]Change{{Kind: "set_line", Surface: "v0.26.9"}}, "refusing to downgrade Surface: go.mod pins v0.27.0"},
		{[]Change{{Kind: "set_line", Surface: "v0.27.3", Substrate: "v0.1.1-0.20250101000000-aaaaaaaaaaaa"}}, "refusing to downgrade Substrate"},
		{[]Change{{Kind: "set_line", Surface: "v0.28.0-rc.1"}}, "not a release"},
		{[]Change{{Kind: "set_line"}, {Kind: "set_line"}}, "only one set_line"},
		{[]Change{{Kind: "add_module", Module: "desk"}}, "already has the module desk"},
		{[]Change{{Kind: "add_module", Module: "Bad Id"}}, "not a module id"},
		{[]Change{{Kind: "remove_module", Module: "notes"}}, "has no module notes"},
		{[]Change{{Kind: "set_field", Field: "app", Value: "x"}}, "only title and addr"},
		{[]Change{{Kind: "set_field", Field: "title", Value: "a\nb"}}, "one non-empty line"},
		{[]Change{{Kind: "set_field", Field: "addr", Value: "nowhere"}}, "not host:port"},
	}
	for _, tc := range bad {
		_, err := Normalize(app, testLine, tc.changes)
		if err == nil || !errors.Is(err, ErrBadInput) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.changes, err, tc.want)
		}
	}

	// An npm pin ahead of go.mod counts too.
	ahead := testApp("abc")
	ahead.NPM[0].Version = "0.27.4"
	if _, err := Normalize(ahead, testLine, []Change{{Kind: "set_line"}}); err == nil || !strings.Contains(err.Error(), "@hollis-labs/surface-page in package.json pins v0.27.4") {
		t.Errorf("npm ahead: %v", err)
	}
	// A line whose Substrate is older than the app's keeps the app's instead of failing (and,
	// unchanged, leaves it out).
	newer := testApp("abc")
	newer.Go.Substrate = "v0.1.1-0.20261201000000-bbbbbbbbbbbb"
	got, err = Normalize(newer, testLine, []Change{{Kind: "set_line"}})
	if err != nil || got[0].Substrate != "" {
		t.Errorf("older line substrate: %+v %v", got, err)
	}
	// An app that has moved to manifold.yaml: set_line only, generating from the surface.yaml
	// kept beside it; refused without one.
	moved := testApp("abc")
	moved.Key, moved.Path, moved.Manifest = "acme/desk:cmd/desk/manifold.yaml", "cmd/desk/manifold.yaml", "manifold.yaml"
	if _, err := Normalize(moved, testLine, []Change{{Kind: "set_line"}}); err == nil || !strings.Contains(err.Error(), "described by manifold.yaml alone") {
		t.Errorf("manifold.yaml alone: %v", err)
	}
	moved.SurfaceYAML = "cmd/desk/surface.yaml"
	if _, err := Normalize(moved, testLine, []Change{{Kind: "set_line"}}); err != nil {
		t.Errorf("set_line beside surface.yaml: %v", err)
	}
	for _, c := range []Change{{Kind: "add_module", Module: "notes"}, {Kind: "remove_module", Module: "desk"}, {Kind: "set_field", Field: "title", Value: "D"}} {
		if _, err := Normalize(moved, testLine, []Change{c}); err == nil || !strings.Contains(err.Error(), "plans do not edit yet") {
			t.Errorf("%s on a manifold.yaml app: %v", c.Kind, err)
		}
	}
	steps := plannedSteps(moved, []Change{{Kind: "set_line", Surface: "v0.27.3"}})
	if last := steps[len(steps)-3]; last.Cmd != "go tool surface generate -f cmd/desk/surface.yaml" {
		t.Errorf("generate step: %+v", last)
	}

	// The line not known yet: a version must be named.
	if _, err := Normalize(app, inventory.Line{}, []Change{{Kind: "set_line"}}); err == nil || !strings.Contains(err.Error(), "not known yet") {
		t.Errorf("no line: %v", err)
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.27.3", "v0.27.0", 1},
		{"v0.27.0", "v0.27.0", 0},
		{"v0.26.9", "v0.27.0", -1},
		{"v0.1.1-0.20261129211305-786189ce2e4c", "v0.1.0", 1},
		{"v0.1.1-0.20261129211305-786189ce2e4c", "v0.1.1", -1},
		{"v0.1.1-0.20261129211305-786189ce2e4c", "v0.1.1-0.20250101000000-aaaaaaaaaaaa", 1},
		{"v1.0.0-rc.2", "v1.0.0-rc.10", -1},
	}
	for _, tc := range cases {
		if got, ok := compareSemver(tc.a, tc.b); !ok || got != tc.want {
			t.Errorf("%s vs %s: %d %v", tc.a, tc.b, got, ok)
		}
	}
}
