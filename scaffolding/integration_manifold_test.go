package scaffolding_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/substrate/folio/service"
	"gopkg.in/yaml.v3"
)

func TestManifoldDeskRequiresExplicitToolVersion(t *testing.T) {
	svc := service.New(service.Options{BundledFS: surfaceCatalog(t), UserDir: t.TempDir()})
	_, err := svc.New(service.NewOptions{PresetID: "manifold-desk", TargetDir: filepath.Join(t.TempDir(), "app"), Inputs: map[string]any{"repo_name": "ready-desk", "go_version": "1.2.3"}})
	if err == nil || !strings.Contains(err.Error(), "manifold_version") {
		t.Fatalf("missing feature-bearing CLI version should fail before rendering: %v", err)
	}
}

// This is an executable consumer test, not a source snapshot. A binary override
// can exercise an unpublished producer, but is explicitly provisional evidence.
func TestManifoldDeskAcceptance(t *testing.T) {
	if os.Getenv("FOLIO_MANIFOLD_ACCEPTANCE") != "1" {
		t.Skip("set FOLIO_MANIFOLD_ACCEPTANCE=1, FOLIO_MANIFOLD_VERSION and BOM-derived FOLIO_GO_VERSION; npm/network required")
	}
	version := os.Getenv("FOLIO_MANIFOLD_VERSION")
	if version == "" {
		t.Fatal("FOLIO_MANIFOLD_VERSION is required; do not infer a future release")
	}
	floor := os.Getenv("FOLIO_GO_VERSION")
	if floor == "" {
		t.Fatal("FOLIO_GO_VERSION must come from the selected Substrate BOM; no separate test default")
	}
	bin := os.Getenv("FOLIO_MANIFOLD_BIN")
	if bin != "" {
		if !filepath.IsAbs(bin) {
			t.Fatal("FOLIO_MANIFOLD_BIN must be absolute")
		}
		t.Log("PROVISIONAL producer override: this run does not prove the rendered tools/go.mod release")
	}
	for _, shared := range []string{"", "notes"} {
		name := shared
		if name == "" {
			name = "app-owned-only"
		}
		t.Run(name, func(t *testing.T) {
			inputs := map[string]any{"repo_name": "ready-desk", "go_version": floor}
			inputs["manifold_version"], inputs["shared_modules"] = version, shared
			dir := renderSurface(t, "manifold-desk", inputs)
			env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-buildvcs=false")
			run := func(command string, args ...string) {
				t.Helper()
				cmd := exec.Command(command, args...)
				cmd.Dir, cmd.Env = dir, env
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s %v: %v\n%s", command, args, err, out)
				}
			}
			makeApp := func(target string) {
				t.Helper()
				args := []string{target}
				if bin != "" {
					args = append(args, "MANIFOLD="+bin)
				}
				run("make", args...)
			}
			if bin == "" {
				makeApp("tools")
			}
			makeApp("runtime-deps")
			run("npm", "install")
			makeApp("install-ui")
			// A second app-owned module exercises both public contracts and module discovery.
			// Reuse the example's behavior with a distinct ID; neither SDK nor collection changes.
			for _, file := range []string{"start.go", "start_test.go", "web/index.tsx"} {
				src := readFile(t, filepath.Join(dir, "modules/start", file))
				dst := filepath.Join(dir, "modules/extra", strings.ReplaceAll(file, "start", "extra"))
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dst, []byte(strings.ReplaceAll(src, "start", "extra")), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			manifest := filepath.Join(dir, "cmd/ready-desk/manifold.yaml")
			var app map[string]any
			if err := yaml.Unmarshal([]byte(readFile(t, manifest)), &app); err != nil {
				t.Fatal(err)
			}
			mods := app["modules"].(map[string]any)
			mods["add"] = append(mods["add"].([]any), "extra")
			data, err := yaml.Marshal(app)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest, data, 0o644); err != nil {
				t.Fatal(err)
			}
			makeApp("generate")
			run("go", "mod", "tidy")
			// Stage a disposable baseline for generate-check. No commit is necessary.
			run("git", "init", "-q")
			run("git", "add", ".")
			makeApp("check")
			driveManifoldApp(t, filepath.Join(dir, "bin/ready-desk"), shared != "")
		})
	}
}
