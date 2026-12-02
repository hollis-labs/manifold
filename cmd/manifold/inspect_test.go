package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/hollis-labs/manifold/conformance"
	"github.com/hollis-labs/manifold/discovery"
	"github.com/hollis-labs/manifold/inventory"
	"github.com/hollis-labs/manifold/manifest"
)

func TestPrebootCommandHelpDoesNotInspectOrGenerate(t *testing.T) {
	t.Chdir(t.TempDir()) // No app, credentials, dependency graph or running service.
	var stdout, stderr bytes.Buffer
	ctx := context.Background()
	for name, run := range map[string]func() int{
		"inspect":  func() int { return runInspect(ctx, []string{"--help"}, &stdout, &stderr) },
		"generate": func() int { return runGenerate(ctx, []string{"--help"}, &stdout, &stderr, manifest.Options{}) },
		"check":    func() int { return runCheck(ctx, []string{"--help"}, &stdout, &stderr, conformance.Options{}) },
		"pins":     func() int { return runPins(ctx, []string{"--help"}, &stdout, &stderr) },
		"apps": func() int {
			return runCLI(ctx, "apps", []string{"--help"}, &stdout, &stderr, func(context.Context, inventory.Config) (*inventory.Inventory, error) {
				t.Fatal("help invoked inventory provider")
				return nil, nil
			})
		},
	} {
		if code := run(); code != 0 {
			t.Errorf("%s help: exit %d", name, code)
		}
	}
}

func TestInspectCLIJSONAndUsage(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.MkdirAll(filepath.Join(root, "cmd", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("go.mod", []byte("module example.com/demo\ngo 1.26.11\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("cmd/demo/manifold.yaml", []byte("app: demo\nauth: identity\nmodules:\n  core: none\n  reason: local app\n  sources: []\n  add: [extra]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("modules/extra", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("modules/extra/extra.go", []byte("package extra\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runInspect(context.Background(), []string{"--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("%d: %s", code, stderr.String())
	}
	var r discovery.Report
	if err := json.Unmarshal(stdout.Bytes(), &r); err != nil || r.App != "demo" || r.Auth != "identity" {
		t.Fatalf("invalid report: %v %s", err, stdout.String())
	}
	if code := runInspect(context.Background(), []string{"unexpected"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unexpected args accepted: %d", code)
	}
	if code := runInspect(context.Background(), []string{"-f", "missing.yaml"}, &stdout, &stderr); code != 1 {
		t.Fatalf("missing manifest not fatal: %d", code)
	}
}
