//go:build integration

package manifest_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/manifold/manifest"
)

// TestIsolatedGeneratorCompatibility uses two real SDK releases, with representative
// app-owned and shared modules. Replacements exist ONLY in disposable fixtures: the CLI
// under review and a compatible synthetic collection, not an unpublished producer release.
// No server is started. Run explicitly with: go test -tags=integration ./manifest -run TestIsolatedGeneratorCompatibility -v
func TestIsolatedGeneratorCompatibility(t *testing.T) {
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, pin := range []string{"v0.28.1", "v0.28.9"} {
		t.Run(pin, func(t *testing.T) {
			root := t.TempDir()
			app := filepath.Join(root, "app")
			collection := filepath.Join(root, "collection")
			write := func(base, name, body string) {
				t.Helper()
				p := filepath.Join(base, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			run := func(dir string, argv ...string) string {
				t.Helper()
				c := exec.CommandContext(t.Context(), argv[0], argv[1:]...)
				c.Dir = dir
				c.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "MANIFOLD_DATA_DIR="+filepath.Join(root, "data"))
				out, err := c.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v\n%s", strings.Join(argv, " "), err, out)
				}
				return string(out)
			}
			write(app, "go.mod", fmt.Sprintf("module example.com/compat\n\ngo 1.26.11\n\nrequire (\n github.com/hollis-labs/surface %s\n example.com/collection v0.1.0\n)\nreplace example.com/collection => %s\n", pin, filepath.ToSlash(collection)))
			write(collection, "go.mod", "module example.com/collection\n\ngo 1.26.11\nrequire github.com/hollis-labs/surface v0.28.1\n")
			moduleGo := func(id string) string {
				return fmt.Sprintf(`package %s
import "github.com/hollis-labs/surface/module"
type mod struct{module.Base}
func init(){module.Register(&mod{})}
func (*mod) Manifest() module.Manifest{return module.Manifest{ID:%q, Title:%q, Views:[]module.View{{ID:%q,Title:%q,Render:module.Component(%q)}}}}
`, id, id, id, id, id, id+"/home")
			}
			moduleWeb := func(id string) string {
				return fmt.Sprintf("import type { ModuleWeb } from '@hollis-labs/surface-page/sdk'\nimport type { ReactNode } from 'react'\nimport type { SharedLabel } from '@/shared-types'\nconst label: SharedLabel = 'Shared'\nconst content: ReactNode = label\nexport default {views:{%q: () => content}} satisfies ModuleWeb\n", id+"/home")
			}
			write(app, "src/shared-types.ts", "export type SharedLabel = string\n")
			write(app, "modules/owned/owned.go", moduleGo("owned"))
			write(app, "modules/owned/web/index.tsx", moduleWeb("owned"))
			write(collection, "modules/shared/shared.go", moduleGo("shared"))
			write(collection, "modules/shared/web/index.tsx", moduleWeb("shared"))
			write(collection, "collection.json", `{"surface":"v0.28.1","modules":[{"id":"shared","package":"example.com/collection/modules/shared","web":"modules/shared/web/index.tsx","registryItems":["button"]}]}`)
			write(app, "cmd/compat/manifold.yaml", `app: compat
auth: off
reason: disposable generator compatibility fixture
modules:
 core: none
 reason: representative app and shared modules
 sources: [{module: example.com/collection, web_prefix: "@collection/modules/", catalog: collection.json}]
 add: [owned, {id: shared, web: ../collection/modules/shared/web/index.tsx}]
`)
			// Separate tool graph; invocation remains at the app root, including generator subprocesses.
			write(app, "tools/go.mod", fmt.Sprintf("module example.com/compat/tools\n\ngo 1.26.11\nrequire github.com/hollis-labs/manifold v0.0.0\nreplace github.com/hollis-labs/manifold => %s\ntool github.com/hollis-labs/manifold/cmd/manifold\n", filepath.ToSlash(repo)))
			run(filepath.Join(app, "tools"), "go", "mod", "tidy")
			run(app, "go", "mod", "download", "all")
			// Prepare generation dependencies explicitly; generation must not inherit this
			// setup command's -mod=mod permission to repair the app graph itself.
			run(app, "go", "get", "github.com/hollis-labs/surface/app@"+pin, "github.com/hollis-labs/surface/cmd/surface@"+pin)
			substrate := strings.TrimSpace(run(app, "go", "list", "-m", "-f", "{{.Version}}", "github.com/hollis-labs/substrate"))
			run(app, "go", "get", "github.com/hollis-labs/substrate/cmd/substrate@"+substrate)
			run(app, "go", "tool", "-modfile=tools/go.mod", "manifold", "generate")
			run(app, "go", "mod", "tidy")
			assertPin := func() {
				t.Helper()
				graph := run(app, "go", "list", "-m", "all")
				if !strings.Contains(graph, "github.com/hollis-labs/surface "+pin+"\n") || strings.Contains(graph, "github.com/hollis-labs/manifold ") {
					t.Fatalf("tool leaked into app graph:\n%s", graph)
				}
				selected := strings.TrimSpace(run(app, "go", "list", "-f", "{{.Module.Version}}", "github.com/hollis-labs/surface/app"))
				if selected != pin {
					t.Fatalf("runtime package selected %s, want %s", selected, pin)
				}
			}
			assertPin()
			before, err := os.ReadFile(filepath.Join(app, "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			beforeSum, err := os.ReadFile(filepath.Join(app, "go.sum"))
			if err != nil {
				t.Fatal(err)
			}
			run(app, "go", "tool", "-modfile=tools/go.mod", "manifold", "generate")
			after, _ := os.ReadFile(filepath.Join(app, "go.mod"))
			afterSum, _ := os.ReadFile(filepath.Join(app, "go.sum"))
			if string(before) != string(after) || string(beforeSum) != string(afterSum) {
				t.Fatal("regeneration changed the app dependency graph")
			}
			run(app, "go", "build", "-buildvcs=false", "-o", filepath.Join(root, "compat"), "./cmd/compat")
			assertPin()
			producer := strings.TrimSpace(run(app, "go", "list", "-modfile=tools/go.mod", "-m", "github.com/hollis-labs/surface"))
			t.Logf("tool producer %s; app runtime %s; full graph and runtime package selection preserved; Go binary built", producer, pin)

			// Compile external collection source with the production app's compiler settings.
			// The collection remains outside the app and has no node_modules of its own.
			write(app, "package.json", fmt.Sprintf(`{"private":true,"type":"module","dependencies":{"@hollis-labs/surface-page":%q,"react":"19.3.0","react-dom":"19.3.0"},"devDependencies":{"typescript":"5.9.3","@hollis-labs/surface-ui":%q,"@types/react":"19.2.14","@types/react-dom":"19.2.3"}}`, strings.TrimPrefix(pin, "v"), strings.TrimPrefix(pin, "v")))
			run(app, "npm", "install", "--ignore-scripts", "--no-audit", "--no-fund")
			raw, err := os.ReadFile(filepath.Join(app, "web/src/generated/compat.sources.json"))
			if err != nil {
				t.Fatal(err)
			}
			var decl manifest.SourceDeclaration
			if err := json.Unmarshal(raw, &decl); err != nil {
				t.Fatal(err)
			}
			// Use the real app's compiler resolution options, not a harness-only SDK alias.
			configRaw, err := os.ReadFile(filepath.Join(repo, "tsconfig.json"))
			if err != nil {
				t.Fatal(err)
			}
			var config map[string]any
			if err := json.Unmarshal(configRaw, &config); err != nil {
				t.Fatal(err)
			}
			compiler := config["compilerOptions"].(map[string]any)
			delete(compiler, "types") // This tiny fixture does not use Vite/node globals.
			config["include"] = []string{"web/src/generated/compat.ts", "modules"}

			raw, err = json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			write(app, "tsconfig.json", string(raw))
			run(app, "node", "node_modules/typescript/bin/tsc", "--noEmit")
			// Check actual SDK types are enforced rather than bypassed by the resolution plumbing.
			write(collection, "modules/shared/web/index.tsx", "import type { ModuleWeb } from '@hollis-labs/surface-page/sdk'\nexport default {views:{broken: 42}} satisfies ModuleWeb\n")
			bad := exec.CommandContext(t.Context(), "node", "node_modules/typescript/bin/tsc", "--noEmit")
			bad.Dir = app
			output, err := bad.CombinedOutput()
			if err == nil || !strings.Contains(string(output), "TS2322") {
				t.Fatalf("SDK types not enforced: %v %s", err, output)
			}
			write(collection, "modules/shared/web/index.tsx", moduleWeb("shared"))
			items, err := decl.RequiredRegistryItems(app)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) == 0 {
				t.Fatal("missing app-selected registry requirements")
			}
			// Exercise the actual app-installed registry installer against a local registry.
			// Each selected root depends on one shared item; an unrelated item must stay out.
			for _, item := range append(append([]string{}, items...), "shared-dependency", "unrelated") {
				entry := map[string]any{"name": item, "type": "registry:ui", "files": []map[string]string{{"path": item + ".tsx", "type": "registry:ui", "content": "export const value = 1\n"}}}
				if item != "shared-dependency" && item != "unrelated" {
					entry["registryDependencies"] = []string{"shared-dependency"}
				}
				raw, err := json.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
				write(app, "fixture-registry/"+item+".json", string(raw))
			}
			write(app, "ui.lock.json", `{"registry":"fixture-registry","uiDir":"src/components/ui","items":{}}`)
			run(app, "go", "tool", "-modfile=tools/go.mod", "manifold", "generate", "--install-ui")
			raw, err = os.ReadFile(filepath.Join(app, "ui.lock.json"))
			if err != nil {
				t.Fatal(err)
			}
			var lock struct {
				Items map[string]json.RawMessage `json:"items"`
			}
			if err := json.Unmarshal(raw, &lock); err != nil {
				t.Fatal(err)
			}
			for _, item := range append(items, "shared-dependency") {
				if _, ok := lock.Items[item]; !ok {
					t.Fatalf("required closure item %s not installed", item)
				}
			}
			if _, ok := lock.Items["unrelated"]; ok {
				t.Fatal("unselected registry item installed")
			}
			assertPin()
			if pin == "v0.28.9" {
				file := filepath.Join(app, "cmd/compat/manifold.yaml")
				raw, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				write(app, "cmd/compat/manifold.yaml", string(raw)+"home: owned\nmenu:\n groups: [{id: work, title: Work, order: 1}]\n items: [{view: owned, group: work}]\n pins: [{view: shared, icon: star, label: Shared}]\ndev_only: [surface.gallery]\n")
				run(app, "go", "tool", "-modfile=tools/go.mod", "manifold", "generate")
				run(app, "node", "node_modules/typescript/bin/tsc", "--noEmit")
			}
			t.Logf("generated web typechecked against page SDK %s; its surface-ui installed the selected registry closure offline", pin)
		})
	}
}
