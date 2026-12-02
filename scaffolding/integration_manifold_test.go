package scaffolding_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/manifold/folio/service"
	"gopkg.in/yaml.v3"
)

func TestManifoldDeskRequiresExplicitToolVersion(t *testing.T) {
	svc := service.New(service.Options{BundledFS: surfaceCatalog(t), UserDir: t.TempDir()})
	_, err := svc.New(service.NewOptions{PresetID: "manifold-desk", TargetDir: filepath.Join(t.TempDir(), "app"), Inputs: map[string]any{"repo_name": "ready-desk", "go_version": "1.2.3"}})
	if err == nil || !strings.Contains(err.Error(), "manifold_version") {
		t.Fatalf("missing feature-bearing CLI version should fail before rendering: %v", err)
	}
}

// Exercise the candidate pack with published Folio, CLI, SDK and collection artifacts.
// The pack itself still needs publication and a final tagged-consumer readback.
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
	if os.Getenv("FOLIO_MANIFOLD_BIN") != "" {
		t.Fatal("release acceptance requires the published CLI, without FOLIO_MANIFOLD_BIN")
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
			env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly")
			run := func(command string, args ...string) string {
				t.Helper()
				cmd := exec.Command(command, args...)
				cmd.Dir, cmd.Env = dir, env
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s %v: %v\n%s", command, args, err, out)
				}
				return string(out)
			}
			makeApp := func(target string) {
				t.Helper()
				run("make", target)
			}
			// A real disposable fixture commit permits normal VCS metadata in builds.
			gitIn(t, dir, "init", "-q")
			gitIn(t, dir, "add", ".")
			gitIn(t, dir, "commit", "-q", "-m", "render fixture")
			makeApp("tools")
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
			// Finalize the full graph checksums before committing the app, as setup does.
			makeApp("app-deps")
			gitIn(t, dir, "add", ".")
			gitIn(t, dir, "commit", "-q", "-m", "app-owned extension fixture")
			if shared != "" {
				// Reproduce a fresh CI checkout: only download the isolated tool graph
				// into an EMPTY module cache. Its downloads must not mask missing app sources.
				cold := t.TempDir()
				env = append(env, "GOMODCACHE="+cold)
				// Go cache entries are readonly; clean only this disposable cache before TempDir cleanup.
				t.Cleanup(func() { run("go", "clean", "-modcache") })
				run("go", "mod", "download", "-modfile=tools/go.mod")
				var selected struct{ Dir string }
				out := run("go", "list", "-m", "-json", "github.com/hollis-labs/manifold-modules")
				if err := json.Unmarshal([]byte(out), &selected); err != nil {
					t.Fatal(err)
				}
				if selected.Dir != "" {
					t.Fatal("cold-cache precondition failed: tools-only download already populated the app collection")
				}
				t.Log("cold app cache: collection source absent after tools-only download")
			}
			makeApp("check")
			if status := gitIn(t, dir, "status", "--porcelain"); status != "" {
				t.Fatalf("checking a committed app changed its sources or dependency pins:\n%s", status)
			}
			driveManifoldApp(t, filepath.Join(dir, "bin/ready-desk"), shared != "")
		})
	}
}
