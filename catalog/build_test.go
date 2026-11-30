package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hollis-labs/manifold/inventory"
)

const (
	fakeCred     = "fake-credential-0001"
	substrateSHA = "786189ce2e4c514d045f46d28e1487dcc78fee73"
)

// fakeGitHub serves the two preset trees. fail makes the folio listing answer 500 with body.
type fakeGitHub struct {
	mu    sync.Mutex
	auth  []string
	paths []string
	fail  string
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	f.paths = append(f.paths, r.URL.Path+"?"+r.URL.RawQuery)
	fail := f.fail
	f.mu.Unlock()
	dir := func(names ...string) {
		var out []map[string]string
		for _, n := range names {
			typ := "dir"
			if strings.Contains(n, ".") {
				typ = "file"
			}
			out = append(out, map[string]string{"name": n, "type": typ})
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	raw := func(s string) { _, _ = w.Write([]byte(s)) }
	q := r.URL.Query().Get("ref")
	switch p := r.URL.Path; {
	case p == "/repos/hollis-labs/surface/contents/scaffolding/presets" && q == "v0.27.3":
		dir("surface-ui", "README.md", "surface-desk", "not-a-preset")
	case p == "/repos/hollis-labs/surface/contents/scaffolding/presets/surface-desk/preset.yaml" && q == "v0.27.3":
		b, _ := os.ReadFile("testdata/desk.preset.yaml")
		_, _ = w.Write(b)
	case p == "/repos/hollis-labs/surface/contents/scaffolding/presets/surface-ui/preset.yaml" && q == "v0.27.3":
		raw("id: surface-ui\nversion: 0.1.0\ndescription: The interface layer\nlayer_only: true\ninputs:\n  - name: repo_name\n    type: string\n    required: true\n")
	case p == "/repos/hollis-labs/substrate/commits/786189ce2e4c" || p == "/repos/hollis-labs/substrate/commits/main":
		if r.Header.Get("Accept") != "application/vnd.github.sha" {
			http.Error(w, "want the sha media type", http.StatusBadRequest)
			return
		}
		raw(substrateSHA + "\n")
	case p == "/repos/hollis-labs/substrate/contents/folio/presets" && q == substrateSHA:
		if fail != "" {
			w.WriteHeader(http.StatusInternalServerError)
			raw(`{"message":"` + fail + `"}`)
			return
		}
		dir("go-lib", "base")
	case p == "/repos/hollis-labs/substrate/contents/folio/presets/base/preset.yaml" && q == substrateSHA:
		raw("id: base\nversion: 0.2.0\ndescription: Minimal Go project layout\ninputs:\n  - name: repo_name\n    type: string\n    required: true\n")
	case p == "/repos/hollis-labs/substrate/contents/folio/presets/go-lib/preset.yaml" && q == substrateSHA:
		raw("id: go-lib\nversion: 0.3.0\ndescription: A Go library\ncomposes:\n  - id: go-baseline\n")
	default:
		w.WriteHeader(http.StatusNotFound)
		raw(`{"message":"Not Found"}`)
	}
}

func testLine() inventory.Line {
	return inventory.Line{Surface: "v0.27.3", Substrate: "v0.1.1-0.20261129211305-786189ce2e4c", NPM: map[string]string{"@hollis-labs/surface-page": "0.27.3"}}
}

func tokenDir(t *testing.T, orgs ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, org := range orgs {
		if err := os.WriteFile(filepath.Join(dir, org), []byte(fakeCred+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testConfig(srv *httptest.Server, dir string, line inventory.Line) Config {
	return Config{
		Line:      func(context.Context) (inventory.Line, error) { return line, nil },
		HTTP:      srv.Client(),
		GitHubAPI: srv.URL,
		TokenDir:  dir,
		Now:       func() time.Time { return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) },
	}
}

func TestBuild(t *testing.T) {
	gh := &fakeGitHub{}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	c, err := Build(context.Background(), testConfig(srv, tokenDir(t, "hollis-labs"), testLine()))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Errors) != 0 {
		t.Errorf("errors: %v", c.Errors)
	}
	if c.Line.Surface != "v0.27.3" || !c.GeneratedAt.Equal(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("line %+v at %v", c.Line, c.GeneratedAt)
	}
	mods, _, _ := SurfaceModules()
	if len(c.SurfaceModules) != len(mods) || len(mods) == 0 {
		t.Errorf("%d modules, embedded %d", len(c.SurfaceModules), len(mods))
	}
	var got []string
	for _, p := range c.Presets {
		got = append(got, p.Source+":"+p.ID+"@"+p.Ref+":"+p.Path)
	}
	want := []string{
		"surface:surface-desk@v0.27.3:scaffolding/presets/surface-desk",
		"surface:surface-ui@v0.27.3:scaffolding/presets/surface-ui",
		"folio:base@" + substrateSHA + ":folio/presets/base",
		"folio:go-lib@" + substrateSHA + ":folio/presets/go-lib",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("presets:\n got %v\nwant %v", got, want)
	}
	if p := c.FindPresets("surface-desk", ""); len(p) != 1 || p[0].Repo != SurfaceRepo || len(p[0].Inputs) != 6 || len(p[0].Composes) != 2 {
		t.Errorf("surface-desk: %+v", p)
	}
	if p := c.FindPresets("go-lib", SourceFolio); len(p) != 1 || p[0].Repo != SubstrateRepo || p[0].Composes[0] != "go-baseline" || p[0].Inputs == nil {
		t.Errorf("go-lib: %+v", p)
	}
	for _, a := range gh.auth {
		if a != "Bearer "+fakeCred {
			t.Fatalf("a call went without the org's token: %q", a)
		}
	}
	b, _ := json.Marshal(c)
	for _, key := range []string{`"generated_at":`, `"line":{"surface":"v0.27.3"`, `"surface_modules":[`, `"presets":[`, `"layer_only":`, `"composes":[`, `"inputs":[`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("JSON lacks %s", key)
		}
	}
}

// With a token directory, an org without a token fails closed: no call is made.
func TestBuildFailsClosed(t *testing.T) {
	gh := &fakeGitHub{}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	_, err := Build(context.Background(), testConfig(srv, tokenDir(t, "another-org"), testLine()))
	if err == nil || !strings.Contains(err.Error(), "no preset could be read") || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("err: %v", err)
	}
	if len(gh.paths) != 0 {
		t.Errorf("calls were made without a token: %v", gh.paths)
	}
}

// Without a token directory the calls go unauthenticated; no other credential is looked for.
func TestBuildUnauthenticated(t *testing.T) {
	t.Setenv(inventory.TokenDirEnv, "")
	t.Setenv("GITHUB_TOKEN", "must-not-be-used")
	gh := &fakeGitHub{}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	c, err := Build(context.Background(), testConfig(srv, "", testLine()))
	if err != nil || len(c.Presets) != 4 {
		t.Fatalf("%v %+v", err, c)
	}
	for _, a := range gh.auth {
		if a != "" {
			t.Fatalf("an Authorization header was sent: %q", a)
		}
	}
}

// A source that fails is an error in the catalog, with no token in its text; the other's
// presets are kept.
func TestBuildPartialScrubbed(t *testing.T) {
	gh := &fakeGitHub{fail: "upstream said " + fakeCred}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	c, err := Build(context.Background(), testConfig(srv, tokenDir(t, "hollis-labs"), testLine()))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Presets) != 2 || len(c.Errors) != 1 || !strings.Contains(c.Errors[0], "folio presets") {
		t.Fatalf("presets %d errors %v", len(c.Presets), c.Errors)
	}
	if strings.Contains(c.Errors[0], fakeCred) || !strings.Contains(c.Errors[0], "[redacted]") {
		t.Errorf("the token was not scrubbed: %s", c.Errors[0])
	}
}

// A line with no Substrate version reads Folio's presets at substrate main, and says so.
func TestBuildNoSubstrate(t *testing.T) {
	gh := &fakeGitHub{}
	srv := httptest.NewServer(gh)
	defer srv.Close()
	line := testLine()
	line.Substrate = ""
	c, err := Build(context.Background(), testConfig(srv, tokenDir(t, "hollis-labs"), line))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Presets) != 4 || len(c.Errors) != 1 || !strings.Contains(c.Errors[0], "substrate main") {
		t.Errorf("presets %d errors %v", len(c.Presets), c.Errors)
	}
}

func TestBuildNeedsLine(t *testing.T) {
	cfg := Config{Line: func(context.Context) (inventory.Line, error) { return inventory.Line{}, context.DeadlineExceeded }}
	if _, err := Build(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "version line") {
		t.Errorf("err: %v", err)
	}
}

func TestEmbeddedModules(t *testing.T) {
	mods, version, err := SurfaceModules()
	if err != nil || version == "" || len(mods) < 20 {
		t.Fatalf("%d modules at %q: %v", len(mods), version, err)
	}
	for i, m := range mods {
		if i > 0 && mods[i-1].ID >= m.ID {
			t.Errorf("not sorted: %s before %s", mods[i-1].ID, m.ID)
		}
		if m.Package == "" || m.Views == nil || m.Commands == nil || m.Tools == nil || m.Settings == nil {
			t.Errorf("%s: %+v", m.ID, m)
		}
		for _, tool := range m.Tools {
			switch tool.Level {
			case "read", "act", "write", "confirm":
			default:
				t.Errorf("%s: level %q", tool.Name, tool.Level)
			}
		}
	}
	if m, ok := FindModule("notes"); !ok || m.Title == "" {
		t.Errorf("notes: %+v", m)
	}
	if _, ok := FindModule("nothing"); ok {
		t.Error("found a module that is not there")
	}
}
