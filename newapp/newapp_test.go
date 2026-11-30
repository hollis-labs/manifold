package newapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func engine(t *testing.T) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	e, err := New(Options{TempDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e, dir
}

func empty(t *testing.T, dir string) {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("the temporary directory was not removed: %v", left)
	}
}

func TestPresets(t *testing.T) {
	e, _ := engine(t)
	ps := e.Presets()
	var ids []string
	for _, p := range ps {
		ids = append(ids, p.ID+"/"+p.Source)
	}
	// Folio's own presets compose only Folio's layers, so none is a Surface app; the pack's
	// surface-ui is a layer.
	if strings.Join(ids, ",") != "surface-desk/surface,surface-app/surface" {
		t.Fatalf("presets: %v", ids)
	}
	desk := ps[0]
	if !desk.Desk || ps[1].Desk || desk.Version == "" || desk.Description == "" {
		t.Errorf("surface-desk: %+v", desk)
	}
	in := map[string]Input{}
	for _, i := range desk.Inputs {
		in[i.Name] = i
	}
	if r := in["repo_name"]; !r.Required || r.Type != "string" || r.Pattern == "" {
		t.Errorf("repo_name: %+v", r)
	}
	if v := in["surface_version"]; v.Default != SurfaceVersion {
		t.Errorf("surface_version default %v, want the pinned %s", v.Default, SurfaceVersion)
	}
	if k := in["kind"]; k.Type != "enum" || len(k.Enum) != 1 || k.Enum[0] != "desk" {
		t.Errorf("kind: %+v", k)
	}
}

func TestPreviewSurfaceDesk(t *testing.T) {
	e, dir := engine(t)
	p, err := e.Preview(context.Background(), Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Preset != "surface-desk" || p.Source != SourceSurface || p.Version == "" {
		t.Errorf("preset: %s %s %s", p.Preset, p.Source, p.Version)
	}
	if p.Inputs["repo_name"] != "demo" || p.Inputs["surface_version"] != SurfaceVersion || p.Inputs["kind"] != "desk" || p.Inputs["port"] != "8300" {
		t.Errorf("resolved inputs: %v", p.Inputs)
	}
	if len(p.Errors) != 0 {
		t.Errorf("errors: %v", p.Errors)
	}

	sy, ok := p.File("cmd/demo/surface.yaml")
	if !ok || sy.Layer != Layer || !sy.Text {
		t.Fatalf("cmd/demo/surface.yaml: %+v", sy)
	}
	var man struct {
		App, Title, Addr string
		Modules          []string
	}
	if err := yaml.Unmarshal([]byte(sy.Content), &man); err != nil || man.App != "demo" || man.Title != "Demo" || man.Addr != "127.0.0.1:8300" || len(man.Modules) != 1 {
		t.Errorf("surface.yaml %+v %v:\n%s", man, err, sy.Content)
	}

	gomod, ok := p.File("go.mod")
	if !ok || gomod.Layer != "surface-desk" {
		t.Fatalf("go.mod: %+v", gomod)
	}
	if !strings.Contains(gomod.Content, "\nrequire github.com/hollis-labs/surface v"+SurfaceVersion+"\n") ||
		!strings.HasPrefix(gomod.Content, "module github.com/hollis-labs/demo\n") {
		t.Errorf("go.mod does not pin Surface exactly:\n%s", gomod.Content)
	}
	for path, layer := range map[string]string{
		"main.go": "surface-desk", "package.json": "surface-ui", "ui.lock.json": "surface-ui",
		"agents/README.md": "agent-dir", ".folio.yaml": "folio", "modules/start/start.go": "surface-desk",
	} {
		if f, ok := p.File(path); !ok || f.Layer != layer || !f.Text || f.Content == "" || f.Mode == "" {
			t.Errorf("%s: %+v", path, f)
		}
	}
	if pj, _ := p.File("package.json"); !strings.Contains(pj.Content, `"`+SurfaceVersion+`"`) {
		t.Errorf("package.json does not pin the Surface packages at %s:\n%s", SurfaceVersion, pj.Content)
	}

	var bytes int64
	for i, f := range p.Files {
		bytes += f.Size
		if i > 0 && p.Files[i-1].Path >= f.Path {
			t.Errorf("files are not sorted: %s, %s", p.Files[i-1].Path, f.Path)
		}
	}
	if p.TreeSummary.Files != len(p.Files) || p.TreeSummary.Bytes != bytes {
		t.Errorf("summary %+v for %d files, %d bytes", p.TreeSummary, len(p.Files), bytes)
	}

	joined := strings.Join(p.Warnings, "\n")
	if !strings.Contains(joined, "github.com/hollis-labs/substrate v0.1.1-0.20261119145946-6a4bb696c942") || !strings.Contains(joined, "cmd/demo/surface.yaml is Manifold's layer") {
		t.Errorf("warnings: %v", p.Warnings)
	}
	steps := strings.Join(p.NextSteps, "\n")
	for _, want := range []string{
		"folio@" + FolioVersion + " --preset-pack surface-v" + SurfaceVersion + "/scaffolding new surface-desk demo --non-interactive --yes",
		"--input repo_name=demo", "--input surface_version=" + SurfaceVersion,
		"go tool surface generate -f cmd/demo/surface.yaml",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("next steps lack %q:\n%s", want, steps)
		}
	}
	empty(t, dir)
}

// This repository was scaffolded from surface-desk at Surface v0.27.3: the same inputs render
// the same bytes .folio.yaml recorded.
func TestPreviewMatchesThisRepository(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", ".folio.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Inputs map[string]any `yaml:"inputs"`
		Files  map[string]struct {
			Digest string `yaml:"digest_at_gen"`
		} `yaml:"files"`
	}
	if err := yaml.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	e, _ := engine(t)
	p, err := e.Preview(context.Background(), Request{Preset: "surface-desk", Source: SourceSurface, Inputs: rec.Inputs})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Files) < 20 {
		t.Fatalf("only %d files recorded", len(rec.Files))
	}
	for path, want := range rec.Files {
		f, ok := p.File(path)
		if !ok {
			t.Errorf("%s: not rendered", path)
			continue
		}
		if f.Truncated || !f.Text {
			continue
		}
		sum := sha256.Sum256([]byte(f.Content))
		if got := "sha256:" + hex.EncodeToString(sum[:]); got != want.Digest {
			t.Errorf("%s: %s, recorded %s", path, got, want.Digest)
		}
	}
	if _, ok := p.File("cmd/manifold/surface.yaml"); !ok {
		t.Error("no cmd/manifold/surface.yaml")
	}
}

func TestPreviewSurfaceApp(t *testing.T) {
	e, dir := engine(t)
	p, err := e.Preview(context.Background(), Request{Preset: "surface-app", Inputs: map[string]any{"repo_name": "site", "surface_version": "0.27.2", "extra": true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		if strings.HasSuffix(f.Path, "surface.yaml") || f.Path == "go.mod" {
			t.Errorf("a plain web app has %s", f.Path)
		}
	}
	if _, ok := p.File("src/App.tsx"); !ok {
		t.Error("no src/App.tsx")
	}
	w := strings.Join(p.Warnings, "\n")
	for _, want := range []string{"no Go server", "surface_version 0.27.2 is not v" + SurfaceVersion, `input "extra" is not declared`} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings lack %q: %v", want, p.Warnings)
		}
	}
	empty(t, dir)
}

func TestPreviewInputErrors(t *testing.T) {
	e, dir := engine(t)
	for _, c := range []struct {
		name  string
		req   Request
		field string
	}{
		{"missing required", Request{Preset: "surface-desk", Inputs: map[string]any{"title": "Demo"}}, "repo_name"},
		{"empty inputs", Request{Preset: "surface-desk"}, "repo_name"},
		{"wrong enum", Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": "demo", "kind": "plain"}}, "kind"},
		{"pattern", Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": "Demo App"}}, "repo_name"},
		{"type", Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": "demo", "port": 8300.0}}, "port"},
		{"no preset", Request{Inputs: map[string]any{"repo_name": "demo"}}, "preset"},
		{"unknown preset", Request{Preset: "nope", Inputs: map[string]any{"repo_name": "demo"}}, "preset"},
		{"a layer", Request{Preset: "surface-ui", Inputs: map[string]any{"repo_name": "demo"}}, "preset"},
		{"not a Surface app", Request{Preset: "go-lib", Inputs: map[string]any{"repo_name": "demo"}}, "preset"},
		{"wrong source", Request{Preset: "surface-desk", Source: SourceFolio, Inputs: map[string]any{"repo_name": "demo"}}, "source"},
		{"bad source", Request{Preset: "surface-desk", Source: "github", Inputs: map[string]any{"repo_name": "demo"}}, "source"},
	} {
		_, err := e.Preview(context.Background(), c.req)
		var ie *InputError
		if !errors.As(err, &ie) || ie.Field != c.field || ie.Message == "" {
			t.Errorf("%s: %v (%+v), want field %s", c.name, err, ie, c.field)
		}
	}
	empty(t, dir)
}

// An app id surface generate refuses renders, with an error saying so.
func TestPreviewLongName(t *testing.T) {
	e, dir := engine(t)
	name := strings.Repeat("a", 41)
	p, err := e.Preview(context.Background(), Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": name}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Errors) != 1 || !strings.Contains(p.Errors[0], "surface generate") {
		t.Errorf("errors: %v", p.Errors)
	}
	empty(t, dir)
}

// A render that runs out of time answers at once; its directory is still removed.
func TestPreviewTimeout(t *testing.T) {
	dir := t.TempDir()
	e, err := New(Options{TempDir: dir, Timeout: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Preview(context.Background(), Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": "demo"}})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err %v, want ErrTimeout", err)
	}
	e.Close()
	empty(t, dir)
}

// Previews render under TempDir and nowhere else: one that cannot make its directory there
// fails, and creates nothing.
func TestPreviewRendersUnderTempDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	e, err := New(Options{TempDir: missing})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	_, err = e.Preview(context.Background(), Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": "demo"}})
	var ie *InputError
	if err == nil || errors.As(err, &ie) {
		t.Fatalf("err %v, want the temporary directory's", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("%s: %v", missing, err)
	}
}

func TestText(t *testing.T) {
	if isText([]byte("a\x00b")) || isText([]byte{0xff, 0xfe}) || !isText([]byte("héllo")) || !isText(nil) {
		t.Error("isText")
	}
	long := strings.Repeat("a", ContentLimit-1) + "é" + "tail"
	if !isText([]byte(long)) {
		t.Error("a rune cut at the limit made a text file binary")
	}
	s, cut := capText([]byte(long), ContentLimit)
	if !cut || len(s) != ContentLimit-1 {
		t.Errorf("capText: %d %v", len(s), cut)
	}
	if s, cut := capText([]byte("short"), ContentLimit); cut || s != "short" {
		t.Errorf("capText short: %q %v", s, cut)
	}
}

func TestHelpers(t *testing.T) {
	for in, want := range map[string]string{"demo": "demo", "a b": "'a b'", "it's": `'it'\''s'`, "": "''", "title=": "title="} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{"Demo": "Demo", "a: b": `"a: b"`, "yes": `"yes"`, "123": `"123"`, "": `""`} {
		if got := yamlString(in); got != want {
			t.Errorf("yamlString(%q) = %s, want %s", in, got, want)
		}
	}
	if got := defaultTitle("my-desk-app"); got != "My Desk App" {
		t.Errorf("defaultTitle: %s", got)
	}
}

// The versions compiled in are go.mod's.
func TestVersionsMatchGoMod(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	mod := string(b)
	for _, want := range []string{
		"github.com/hollis-labs/surface v" + SurfaceVersion + "\n",
		"github.com/hollis-labs/surface/scaffolding " + SurfacePackVersion + "\n",
		"github.com/hollis-labs/substrate/folio " + FolioVersion + "\n",
		"github.com/hollis-labs/substrate " + SubstrateVersion + "\n",
	} {
		if !strings.Contains(mod, want) {
			t.Errorf("go.mod does not require %q", strings.TrimSpace(want))
		}
	}
}
