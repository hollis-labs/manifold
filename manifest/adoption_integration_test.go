//go:build integration

package manifest_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hollis-labs/manifold/manifest"
)

// TestPublishedCollectionAdoption uses the released SDK and collection without replacements.
// A copied producer app exercises its normal npm/Vite/TypeScript configuration, then an
// app-owned module change. It builds binaries/pages but never starts an app or provider.
func TestPublishedCollectionAdoption(t *testing.T) {
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := filepath.WalkDir(repo, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repo, p)
		if e.IsDir() {
			if e.Name() == ".git" || e.Name() == "node_modules" || e.Name() == ".data" || rel == "bin" || strings.HasSuffix(rel, "webui/dist") || rel == "src/generated" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(app, rel), 0755)
		}
		if !e.Type().IsRegular() || e.Name() == ".git" || rel == "deploy.yaml" {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(app, rel), raw, 0644)
	}); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(app, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(app, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var extraEnv []string
	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = app
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly", "GOSUMDB=sum.golang.org", "GONOSUMDB=none", "MANIFOLD_DATA_DIR="+filepath.Join(root, "data"))
		cmd.Env = append(cmd.Env, extraEnv...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		t.Logf("%s %s: passed", name, strings.Join(args, " "))
		return string(out)
	}
	write("cmd/manifold/webui/dist/.gitkeep", "")
	// Both module graph and runtime package selection must agree with the actual producers.
	graph := run("go", "list", "-m", "all")
	for _, pin := range []string{"github.com/hollis-labs/surface v0.29.0\n", "github.com/hollis-labs/manifold-modules v0.1.0\n"} {
		if !strings.Contains(graph, pin) {
			t.Fatalf("missing exact producer %q", pin)
		}
	}
	if strings.Contains(string(read("go.mod")), "replace ") {
		t.Fatal("published proof must have no replacements")
	}
	if strings.TrimSpace(run("go", "list", "-f", "{{.Module.Version}}", "github.com/hollis-labs/surface/app")) != "v0.29.0" {
		t.Fatal("wrong runtime SDK")
	}
	beforeMod, beforeSum := read("go.mod"), read("go.sum")
	// Preserve the producer's own core:none app and test every released collection entry.
	collectionDir, err := manifest.GoListDir(app, manifest.Collection.Module)
	if err != nil {
		t.Fatal(err)
	}
	collection, err := manifest.LoadCollection(collectionDir, manifest.Collection)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"manifold"}
	for _, m := range collection.Modules {
		ids = append(ids, m.ID)
	}
	original := string(read("cmd/manifold/manifold.yaml"))
	selected := strings.Replace(original, "add: [manifold]", "add: ["+strings.Join(ids, ", ")+"]", 1)
	write("cmd/manifold/manifold.yaml", selected)
	run("npm", "ci", "--no-audit", "--no-fund")
	installed := run("go", "run", "./cmd/manifold", "generate", "--install-ui")
	// surface-ui reports optional npm requirements from tagged registry metadata. Install
	// exactly that supported command in this disposable all-module app, without shell eval.
	for _, line := range strings.Split(installed, "\n") {
		if packages, ok := strings.CutPrefix(strings.TrimSpace(line), "npm install --save-exact "); ok {
			run("npm", append([]string{"install", "--save-exact", "--no-audit", "--no-fund"}, strings.Fields(packages)...)...)
		}
	}
	run("go", "run", "./cmd/manifold", "check")
	write("tools/poison.mod", "module example.com/wrong-tool-graph\n\ngo 1.26.11\n")
	extraEnv = []string{"GOFLAGS=-mod=mod -modfile=" + filepath.Join(app, "tools/poison.mod"), "GOWORK=" + filepath.Join(root, "unrelated.work"), "GO111MODULE=off"}
	run("npm", "run", "typecheck")
	run("npm", "run", "build")
	extraEnv = nil
	run("go", "build", "-buildvcs=false", "-o", filepath.Join(root, "all-modules"), "./cmd/manifold")
	var decl manifest.SourceDeclaration
	if err := json.Unmarshal(read("web/src/generated/manifold.sources.json"), &decl); err != nil {
		t.Fatal(err)
	}
	if len(decl.Modules) != len(ids) {
		t.Fatal("not every selected source reached generation")
	}
	featurePackage, featureLock := read("package.json"), read("package-lock.json")
	featureUI := read("ui.lock.json")
	// App feature: a view backed by its own Go manifest, using the installed SDK and app alias.
	write("modules/adoptionprobe/probe.go", `package adoptionprobe
import "github.com/hollis-labs/surface/module"
func init(){module.Register(&mod{})}
type mod struct{module.Base}
func (*mod) Manifest() module.Manifest { return module.Manifest{ID:"adoptionprobe",Title:"Adoption probe",Views:[]module.View{{ID:"adoptionprobe",Title:"Adoption probe",Render:module.Component("adoptionprobe/main")}}} }
`)
	goodWeb := `import type { ModuleWeb } from "@hollis-labs/surface-page/sdk"
import { Text } from "@/components/ui/text"
const web: ModuleWeb = { views: { "adoptionprobe/main": () => <Text>APP_OWNED_ADOPTION_PROBE</Text> } }
export default web
`
	write("modules/adoptionprobe/web/index.tsx", goodWeb)
	write("cmd/manifold/manifold.yaml", strings.Replace(selected, "add: [manifold,", "add: [adoptionprobe, manifold,", 1))
	run("go", "run", "./cmd/manifold", "generate")
	if !bytes.Contains(read("cmd/manifold/surface_wiring.go"), []byte(`"github.com/hollis-labs/manifold/modules/adoptionprobe"`)) {
		t.Fatal("owned Go feature not generated")
	}
	if !bytes.Contains(read("web/src/generated/manifold.ts"), []byte("modules/adoptionprobe/web/index")) {
		t.Fatal("owned web feature not generated")
	}
	run("npm", "run", "typecheck")
	run("npm", "run", "build")
	run("go", "build", "-buildvcs=false", "-o", filepath.Join(root, "owned-change"), "./cmd/manifold")
	found := false
	err = filepath.WalkDir(filepath.Join(app, "cmd/manifold/webui/dist"), func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() && strings.HasSuffix(p, ".js") {
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			found = found || bytes.Contains(raw, []byte("APP_OWNED_ADOPTION_PROBE"))
		}
		return nil
	})
	if err != nil || !found {
		t.Fatalf("owned feature missing from production bundle: %v", err)
	}
	// The normal typecheck checks real SDK contracts, not permissive module declarations.
	write("modules/adoptionprobe/web/index.tsx", strings.Replace(goodWeb, "() => <Text>APP_OWNED_ADOPTION_PROBE</Text>", "42", 1))
	cmd := exec.Command("npm", "run", "typecheck")
	cmd.Dir = app
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "TS2322") {
		t.Fatalf("invalid actual SDK view was not rejected: %v\n%s", err, out)
	}
	if !bytes.Equal(beforeMod, read("go.mod")) || !bytes.Equal(beforeSum, read("go.sum")) {
		t.Fatal("composition edited app dependency files")
	}
	if !bytes.Equal(featurePackage, read("package.json")) || !bytes.Equal(featureLock, read("package-lock.json")) || !bytes.Equal(featureUI, read("ui.lock.json")) {
		t.Fatal("app-owned feature changed frontend dependency or registry pins")
	}
	t.Log("Published collection, normal external TypeScript/Vite, own-module Go/web/bundle, and immutable app pins passed")
}
