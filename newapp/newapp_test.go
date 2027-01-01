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

	"golang.org/x/mod/modfile"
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
	byID := map[string]Preset{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	for _, id := range []string{"manifold-desk", "surface-desk", "surface-app"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing supported preset %s", id)
		}
	}
	if ps[0].ID != "manifold-desk" {
		t.Fatalf("preferred preset: %s", ps[0].ID)
	}
	desk := byID["surface-desk"]
	if !desk.Desk || byID["surface-app"].Desk || desk.Version == "" || desk.Description == "" {
		t.Errorf("surface-desk: %+v", desk)
	}
	in := map[string]Input{}
	for _, i := range desk.Inputs {
		in[i.Name] = i
	}
	if r := in["repo_name"]; !r.Required || r.Type != "string" || r.Pattern == "" {
		t.Errorf("repo_name: %+v", r)
	}
	if v := in["surface_version"]; v.Default != "0.28.9" {
		t.Errorf("surface_version default %v, want the pinned %s", v.Default, "0.28.9")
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
	if p.Inputs["repo_name"] != "demo" || p.Inputs["surface_version"] != "0.28.9" || p.Inputs["kind"] != "desk" || p.Inputs["port"] != "8300" {
		t.Errorf("resolved inputs: %v", p.Inputs)
	}
	if len(p.Errors) != 0 {
		t.Errorf("errors: %v", p.Errors)
	}

	// The preset renders the app's surface.yaml and what `surface generate` writes from it:
	// Manifold's layer adds nothing.
	sy, ok := p.File("cmd/demo/surface.yaml")
	if !ok || sy.Layer != "surface-desk" || !sy.Text {
		t.Fatalf("cmd/demo/surface.yaml: %+v", sy)
	}
	var man struct {
		App, Title, Addr string
		Modules          []string
	}
	if err := yaml.Unmarshal([]byte(sy.Content), &man); err != nil || man.App != "demo" || man.Title != "Demo" || man.Addr != "127.0.0.1:8300" || len(man.Modules) != 1 {
		t.Errorf("surface.yaml %+v %v:\n%s", man, err, sy.Content)
	}
	for _, f := range p.Files {
		if f.Layer == Layer {
			t.Errorf("%s is Manifold's layer, but the preset renders a surface.yaml", f.Path)
		}
		if strings.HasPrefix(f.Path, "agents/") || strings.HasPrefix(f.Path, "internal/agentdir/") || f.Layer == "agent-dir" {
			t.Errorf("surface-desk no longer composes agent-dir, but the preview has %s (%s)", f.Path, f.Layer)
		}
	}

	gomod, ok := p.File("go.mod")
	if !ok || gomod.Layer != "surface-desk" {
		t.Fatalf("go.mod: %+v", gomod)
	}
	if !strings.Contains(gomod.Content, "\nrequire github.com/hollis-labs/surface "+"v0.28.9"+"\n") ||
		!strings.HasPrefix(gomod.Content, "module github.com/hollis-labs/demo\n") {
		t.Errorf("go.mod does not pin Surface at %s exactly:\n%s", "v0.28.9", gomod.Content)
	}
	for path, layer := range map[string]string{
		"package.json": "surface-ui", "ui.lock.json": "surface-ui", "Makefile": "surface-ui",
		".folio.yaml": "folio", "modules/start/start.go": "surface-desk",
		"cmd/demo/main.go": "surface-desk", "web/src/generated/demo.ts": "surface-desk",
	} {
		if f, ok := p.File(path); !ok || f.Layer != layer || !f.Text || f.Content == "" || f.Mode == "" {
			t.Errorf("%s: %+v", path, f)
		}
	}
	if _, ok := p.File("main.go"); ok {
		t.Error("a root main.go: the app's main is cmd/demo/main.go")
	}
	if pj, _ := p.File("package.json"); !strings.Contains(pj.Content, `"`+"0.28.9"+`"`) {
		t.Errorf("package.json does not pin the Surface packages at %s:\n%s", "0.28.9", pj.Content)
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

	if joined := strings.Join(p.Warnings, "\n"); strings.Contains(joined, "Manifold's layer") || strings.Contains(joined, "main.go") {
		t.Errorf("warnings: %v", p.Warnings)
	}
	steps := strings.Join(p.NextSteps, "\n")
	for _, want := range []string{
		"folio@" + FolioVersion + " --preset-pack manifold-scaffolding/scaffolding new surface-desk demo --non-interactive --yes",
		"--input repo_name=demo", "--input surface_version=" + "0.28.9",
		"make setup", "go tool surface generate -f cmd/demo/surface.yaml", "make check",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("next steps lack %q:\n%s", want, steps)
		}
	}
	for _, old := range []string{"rm -r", "mkdir", "go get"} {
		if strings.Contains(steps, old) {
			t.Errorf("next steps have %q, a step of the hand-wired layout:\n%s", old, steps)
		}
	}
	empty(t, dir)
}

// The preview is a function of the preset and its inputs: two renders give the same files, byte
// for byte, and the digests Folio records in .folio.yaml are those files'. For the inputs this
// repository was scaffolded with, the app is cmd/manifold/surface.yaml.
func TestPreviewDeterministic(t *testing.T) {
	inputs := map[string]any{"repo_name": "manifold", "title": "Manifold", "port": "8196"}
	e, dir := engine(t)
	render := func() *Preview {
		t.Helper()
		p, err := e.Preview(context.Background(), Request{Preset: "surface-desk", Source: SourceSurface, Inputs: inputs})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := render(), render()
	if len(a.Files) < 20 || len(a.Files) != len(b.Files) {
		t.Fatalf("%d files, then %d", len(a.Files), len(b.Files))
	}
	digests := map[string]string{}
	for i, f := range a.Files {
		g := b.Files[i]
		if f.Path != g.Path || f.Mode != g.Mode || f.Layer != g.Layer {
			t.Errorf("%s %s %s, then %s %s %s", f.Path, f.Mode, f.Layer, g.Path, g.Mode, g.Layer)
		}
		// .folio.yaml records when it was generated; every other file is the same bytes.
		if f.Path != ".folio.yaml" && (f.Size != g.Size || f.Content != g.Content) {
			t.Errorf("%s differs between two renders", f.Path)
		}
		if f.Text && !f.Truncated {
			sum := sha256.Sum256([]byte(f.Content))
			digests[f.Path] = "sha256:" + hex.EncodeToString(sum[:])
		}
	}
	if strings.Join(a.Warnings, "\n") != strings.Join(b.Warnings, "\n") || strings.Join(a.NextSteps, "\n") != strings.Join(b.NextSteps, "\n") {
		t.Errorf("warnings or next steps differ:\n%v\n%v", a, b)
	}

	rec, _ := a.File(".folio.yaml")
	var m struct {
		Files map[string]struct {
			Digest string `yaml:"digest_at_gen"`
		} `yaml:"files"`
	}
	if err := yaml.Unmarshal([]byte(rec.Content), &m); err != nil || len(m.Files) < 20 {
		t.Fatalf(".folio.yaml: %v, %d files", err, len(m.Files))
	}
	compared := 0
	for path, r := range m.Files {
		if got, ok := digests[path]; ok {
			compared++
			if got != r.Digest {
				t.Errorf("%s: %s, recorded %s", path, got, r.Digest)
			}
		}
	}
	if compared < 20 {
		t.Errorf("only %d of %d recorded digests compared", compared, len(m.Files))
	}

	sy, ok := a.File("cmd/manifold/surface.yaml")
	var man struct{ App string }
	if !ok || yaml.Unmarshal([]byte(sy.Content), &man) != nil || man.App != "manifold" {
		t.Errorf("cmd/manifold/surface.yaml: %+v", sy)
	}
	empty(t, dir)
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
	for _, want := range []string{"no Go server", "surface_version 0.27.2 differs from this preset", `input "extra" is not declared`} {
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

// An app id surface generate refuses is the preset's pattern too: a 400 naming repo_name, and
// nothing renders.
func TestPreviewLongName(t *testing.T) {
	e, dir := engine(t)
	_, err := e.Preview(context.Background(), Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": strings.Repeat("a", 41)}})
	var ie *InputError
	if !errors.As(err, &ie) || ie.Field != "repo_name" {
		t.Fatalf("err %v (%+v), want an input error for repo_name", err, ie)
	}
	empty(t, dir)
}

// A desk preset that renders no surface.yaml gets Manifold's layer: cmd/<app>/surface.yaml, a
// warning saying whose it is, and next steps that write it and generate from it.
func TestShapeAddsSurfaceYAML(t *testing.T) {
	p := Preset{ID: "old-desk", Source: SourceSurface, Desk: true}
	out := &Preview{
		Inputs: map[string]any{"repo_name": "notes", "title": "", "port": "8400", "surface_version": SurfaceVersion},
		Files: []File{
			{Path: "go.mod", Text: true, Layer: "old-desk", Content: "module example.com/notes\n\nrequire github.com/hollis-labs/surface " + SurfaceModVersion + "\n"},
			{Path: "main.go", Text: true, Layer: "old-desk", Content: "package main\n"},
		},
	}
	shape(out, p)
	sy, ok := out.File("cmd/notes/surface.yaml")
	if !ok || sy.Layer != Layer || !sy.Text || sy.Size != int64(len(sy.Content)) {
		t.Fatalf("cmd/notes/surface.yaml: %+v", sy)
	}
	var man struct {
		App, Title, Addr string
		Modules          []string
	}
	if err := yaml.Unmarshal([]byte(sy.Content), &man); err != nil || man.App != "notes" || man.Title != "Notes" || man.Addr != "127.0.0.1:8400" || len(man.Modules) != 1 {
		t.Errorf("surface.yaml %+v %v:\n%s", man, err, sy.Content)
	}
	if out.Files[0].Path != "cmd/notes/surface.yaml" {
		t.Errorf("files are not sorted: %v", out.Files)
	}
	if w := strings.Join(out.Warnings, "\n"); !strings.Contains(w, "cmd/notes/surface.yaml is Manifold's layer, not old-desk's") {
		t.Errorf("warnings: %v", out.Warnings)
	}
	steps := strings.Join(out.NextSteps, "\n")
	for _, want := range []string{
		"mkdir -p cmd/notes   # then write cmd/notes/surface.yaml",
		"go get -tool github.com/hollis-labs/surface/cmd/surface@" + SurfaceModVersion, // go.mod has no tool directive
		"go tool surface generate -f cmd/notes/surface.yaml",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("next steps lack %q:\n%s", want, steps)
		}
	}
	if len(out.Errors) != 0 {
		t.Errorf("errors: %v", out.Errors)
	}

	// A go.mod that already has Surface's generator as a tool needs no go get -tool.
	out = &Preview{
		Inputs: map[string]any{"repo_name": "notes"},
		Files:  []File{{Path: "go.mod", Text: true, Content: "module x\n\ntool (\n\tgithub.com/hollis-labs/surface/cmd/surface\n)\n"}},
	}
	shape(out, p)
	if steps := strings.Join(out.NextSteps, "\n"); strings.Contains(steps, "go get -tool") || !strings.Contains(steps, "go tool surface generate -f cmd/notes/surface.yaml") {
		t.Errorf("next steps with the tool in go.mod:\n%s", steps)
	}

	// The preset's own surface.yaml is left as it is.
	own := File{Path: "cmd/notes/surface.yaml", Text: true, Layer: "old-desk", Content: "app: notes\n"}
	out = &Preview{Inputs: map[string]any{"repo_name": "notes"}, Files: []File{own}}
	shape(out, p)
	if len(out.Files) != 1 || out.Files[0] != own || len(out.Warnings) != 0 {
		t.Errorf("files %+v, warnings %v", out.Files, out.Warnings)
	}

	// An app id `surface generate` refuses is an error, whatever the preset's pattern allowed.
	out = &Preview{Inputs: map[string]any{"repo_name": strings.Repeat("a", 41)}, Files: []File{}}
	shape(out, p)
	if len(out.Errors) != 1 || !strings.Contains(out.Errors[0], "surface generate") {
		t.Errorf("errors: %v", out.Errors)
	}
}

// go.mod pinning Substrate below what Surface requires is a warning.
func TestShapeSubstrateWarning(t *testing.T) {
	out := &Preview{
		Inputs: map[string]any{"repo_name": "demo", "surface_version": SurfaceVersion},
		Files: []File{
			{Path: "go.mod", Text: true, Content: "module x\n\nrequire github.com/hollis-labs/substrate v0.0.1\n"},
			{Path: "cmd/demo/surface.yaml", Text: true, Content: "app: demo\n"},
		},
	}
	shape(out, Preset{ID: "surface-desk", Source: SourceSurface, Desk: true})
	if w := strings.Join(out.Warnings, "\n"); !strings.Contains(w, "pins github.com/hollis-labs/substrate v0.0.1, but Surface v"+SurfaceVersion+" requires "+SubstrateVersion) {
		t.Errorf("warnings: %v", out.Warnings)
	}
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
		"github.com/hollis-labs/manifold/scaffolding " + SurfacePackVersion + "\n",
		"github.com/hollis-labs/manifold/folio " + FolioVersion + "\n",
		"github.com/hollis-labs/substrate " + SubstrateVersion + "\n",
	} {
		if !strings.Contains(mod, want) {
			t.Errorf("go.mod does not require %q", strings.TrimSpace(want))
		}
	}
}

// A maintained composition remains app-owned; the preview must not insert a
// second generator manifest or silently couple its SDK to the producer.
func TestPreviewManifoldDesk(t *testing.T) {
	e, dir := engine(t)
	for _, shared := range []string{"", "notes"} {
		t.Run("shared="+shared, func(t *testing.T) {
			p, err := e.Preview(context.Background(), Request{Preset: "manifold-desk", Inputs: map[string]any{"repo_name": "demo", "shared_modules": shared}})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Errors) != 0 {
				t.Fatal(p.Errors)
			}
			if _, ok := p.File("cmd/demo/surface.yaml"); ok {
				t.Fatal("modern app acquired a legacy manifest")
			}
			file, ok := p.File("cmd/demo/manifold.yaml")
			if !ok {
				t.Fatal("missing app composition")
			}
			var man struct {
				App, Auth, Home string
				Modules         struct {
					Core    string
					Sources []struct {
						Module, Catalog string
						WebPrefix       string `yaml:"web_prefix"`
					}
					Add []string
				}
			}
			if err := yaml.Unmarshal([]byte(file.Content), &man); err != nil {
				t.Fatal(err)
			}
			if man.App != "demo" || man.Auth != "identity" || man.Home != "start" || man.Modules.Core != "none" {
				t.Fatalf("composition: %+v", man)
			}
			if shared == "" {
				if len(man.Modules.Sources) != 0 || strings.Join(man.Modules.Add, ",") != "start" {
					t.Fatalf("implicit shared selection: %+v", man.Modules)
				}
			} else {
				if len(man.Modules.Sources) != 1 || man.Modules.Sources[0].Module != "github.com/hollis-labs/manifold-modules" || strings.Join(man.Modules.Add, ",") != "start,notes" {
					t.Fatalf("selected composition: %+v", man.Modules)
				}
			}
			runtime, _ := p.File("go.mod")
			mod, err := modfile.Parse("go.mod", []byte(runtime.Content), nil)
			if err != nil {
				t.Fatal(err)
			}
			selected := map[string]string{}
			for _, dep := range mod.Require {
				selected[dep.Mod.Path] = dep.Mod.Version
			}
			if selected["github.com/hollis-labs/surface"] != "v"+p.Inputs["surface_version"].(string) || selected["github.com/hollis-labs/manifold"] != "" {
				t.Fatalf("runtime graph: %+v", selected)
			}
			if (selected["github.com/hollis-labs/manifold-modules"] != "") != (shared != "") {
				t.Fatalf("collection selection: %+v", selected)
			}
			tools, _ := p.File("tools/go.mod")
			toolMod, err := modfile.Parse("tools/go.mod", []byte(tools.Content), nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(toolMod.Require) != 1 || toolMod.Require[0].Mod.Path != "github.com/hollis-labs/manifold" || toolMod.Require[0].Mod.Version != GeneratorVersion {
				t.Fatalf("isolated CLI: %+v", toolMod.Require)
			}
			if mod.Go.Version != GoFloor || toolMod.Go.Version != GoFloor {
				t.Fatal("factory did not supply selected BOM floor")
			}
			steps := strings.Join(p.NextSteps, "\n")
			if strings.Contains(steps, "substrate/folio") || strings.Contains(steps, "go tool surface generate") || !strings.Contains(steps, "scaffolding/"+SurfacePackVersion) {
				t.Fatalf("reproduction: %s", steps)
			}
		})
	}
	empty(t, dir)
}

func TestLegacyExplicitSDKChoice(t *testing.T) {
	e, _ := engine(t)
	p, err := e.Preview(context.Background(), Request{Preset: "surface-desk", Inputs: map[string]any{"repo_name": "demo", "surface_version": "0.28.8"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Errors) != 0 {
		t.Fatal(p.Errors)
	}
	file, _ := p.File("go.mod")
	mod, err := modfile.Parse("go.mod", []byte(file.Content), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, dep := range mod.Require {
		if dep.Mod.Path == "github.com/hollis-labs/surface" {
			if dep.Mod.Version != "v0.28.8" {
				t.Fatalf("explicit SDK replaced: %s", dep.Mod.Version)
			}
			return
		}
	}
	t.Fatal("missing selected SDK")
}

func TestDeskRejectsMixedReleaseBeforeRender(t *testing.T) {
	e, _ := engine(t)
	for name, value := range map[string]string{"surface_version": "0.1.0", "collection_version": "v0.1.0", "manifold_version": "v0.1.0", "go_version": "1.15.0"} {
		p, err := e.Preview(context.Background(), Request{Preset: "manifold-desk", Inputs: map[string]any{"repo_name": "demo", "shared_modules": "notes", name: value}})
		if p != nil || err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("%s: expected actionable refusal before rendering, got %v", name, err)
		}
	}
}
