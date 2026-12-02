package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/manifold/manifest"
)

func TestGenerateCommand(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":                      "module example.com/tool\n\ngo 1.26\n",
		"cmd/tool/manifold.yaml":      "app: tool\nhome: tool\nmodules: {core: none, reason: one job, add: [tool]}\n",
		"cmd/tool/surface.yaml":       "app: tool\nmodules: [tool]\n",
		"modules/tool/tool.go":        "package tool\n",
		"modules/tool/web/index.tsx":  "export default {}\n",
		"cmd/other/surface.yaml.keep": "not a manifest\n",
	} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := manifest.Options{Engine: manifest.LinkedEngine, SkipSubstrate: true}
	t.Chdir(root)

	// No -f: cmd/*/manifold.yaml is preferred over the surface.yaml beside it.
	var out, errOut bytes.Buffer
	if code := runGenerate(t.Context(), nil, &out, &errOut, opts); code != 0 {
		t.Fatalf("generate: %d %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "generated tool from "+filepath.Join(root, "cmd", "tool", "manifold.yaml")+": 1 modules [tool]") || errOut.Len() != 0 {
		t.Errorf("output %q, errors %q", out.String(), errOut.String())
	}
	ts, err := os.ReadFile(filepath.Join(root, "web", "src", "generated", "tool.ts"))
	if err != nil || !strings.Contains(string(ts), "from manifold.yaml") || !strings.Contains(string(ts), `"home": "tool"`) {
		t.Errorf("tool.ts: %v\n%s", err, ts)
	}

	// -f surface.yaml: read with a deprecation warning.
	out.Reset()
	errOut.Reset()
	if code := runGenerate(t.Context(), []string{"-f", "cmd/tool/surface.yaml"}, &out, &errOut, opts); code != 0 {
		t.Fatalf("generate -f surface.yaml: %d %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "cmd/tool/surface.yaml: surface.yaml is deprecated") {
		t.Errorf("no deprecation warning: %q", errOut.String())
	}

	// An invalid manifest fails with the reason.
	if err := os.WriteFile(filepath.Join(root, "cmd/tool/manifold.yaml"), []byte("app: tool\nmodules: {core: none, add: [tool]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if code := runGenerate(t.Context(), nil, &out, &errOut, opts); code != 1 || !strings.Contains(errOut.String(), "core: none needs a reason") {
		t.Errorf("invalid manifest: %d %q", code, errOut.String())
	}
	if code := runGenerate(t.Context(), []string{"extra"}, &out, &errOut, opts); code != 2 {
		t.Errorf("a stray argument: %d", code)
	}
}
