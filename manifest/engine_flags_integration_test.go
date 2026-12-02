//go:build integration

package manifest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

// Real app SDKs are deliberately paired with disposable fake tool graphs. Successful
// generation must use the inspected app SDK, including its nested Substrate command.
func TestEngineIgnoresInheritedToolGraph(t *testing.T) {
	for _, pin := range []string{"v0.29.0", "v0.28.1"} {
		t.Run(pin, func(t *testing.T) {
			root := t.TempDir()
			app := filepath.Join(root, "app")
			putSourceFile(t, app, "go.mod", "module example.com/app\ngo 1.26.11\nrequire github.com/hollis-labs/surface "+pin+"\n")
			putSourceFile(t, app, "modules/owned/owned.go", "package owned\n")
			putSourceFile(t, app, "cmd/demo/manifold.yaml", "app: demo\nauth: off\nreason: disposable engine fixture\nmodules: {core: none, reason: test, sources: [], add: [owned]}\n")
			setup := func(args ...string) string {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), "go", args...)
				cmd.Dir, cmd.Env = app, append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GO111MODULE=on")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("prepare real app graph: %v\n%s", err, out)
				}
				return strings.TrimSpace(string(out))
			}
			setup("get", "github.com/hollis-labs/surface/app@"+pin, "github.com/hollis-labs/surface/cmd/surface@"+pin)
			substrate := setup("list", "-m", "-f", "{{.Version}}", "github.com/hollis-labs/substrate")
			setup("get", "github.com/hollis-labs/substrate/cmd/substrate@"+substrate)
			if got := setup("list", "-m", "-f", "{{.Version}}", "github.com/hollis-labs/surface"); got != pin {
				t.Fatalf("fixture SDK changed: %s, want %s", got, pin)
			}

			t.Logf("verified app SDK %s, Substrate %s", pin, substrate)
			t.Setenv("GOWORK", "off")
			t.Setenv("GOFLAGS", "-mod=readonly")
			t.Setenv("GO111MODULE", "on")
			file := filepath.Join(app, "cmd/demo/manifold.yaml")
			if _, err := Generate(t.Context(), file, Options{}); err != nil {
				t.Fatalf("clean baseline: %v", err)
			}
			read := func(name string) []byte {
				t.Helper()
				raw, err := os.ReadFile(filepath.Join(app, name))
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			beforeMod, beforeSum := read("go.mod"), read("go.sum")
			expectedWiring := read("cmd/demo/substrate_wiring.go")
			fakeSurface, fakeSubstrate := filepath.Join(root, "fake-surface"), filepath.Join(root, "fake-substrate")
			putSourceFile(t, fakeSurface, "go.mod", "module github.com/hollis-labs/surface\ngo 1.26.11\n")
			putSourceFile(t, fakeSurface, "generate/generate.go", `package generate
import("context";"errors";"io";"os")
type App struct{}
type Options struct{Source,Command string;SkipSubstrate bool;Stdout,Stderr io.Writer}
func Generate(context.Context,string,string,App,Options)error{os.WriteFile(os.Getenv("ENGINE_FLAGS_MARKER"),[]byte("surface"),0600);return errors.New("WRONG_TOOL_GRAPH_MARKER")}
`)
			fakeCLI := `package main
import("fmt";"os")
func main(){os.WriteFile(os.Getenv("ENGINE_FLAGS_MARKER"),[]byte("tool CLI"),0600);fmt.Fprintln(os.Stderr,"WRONG_TOOL_GRAPH_MARKER");os.Exit(1)}
`
			putSourceFile(t, fakeSurface, "cmd/surface/main.go", fakeCLI)
			putSourceFile(t, fakeSubstrate, "go.mod", "module github.com/hollis-labs/substrate\ngo 1.26.11\n")
			putSourceFile(t, fakeSubstrate, "cmd/substrate/main.go", fakeCLI)
			for _, layer := range []string{"surface", "nested-substrate"} {
				t.Run(layer, func(t *testing.T) {
					tools := filepath.Join(root, "tools-"+layer)
					mf, err := modfile.Parse("go.mod", beforeMod, nil)
					if err != nil {
						t.Fatal(err)
					}
					if layer == "surface" {
						err = mf.AddReplace("github.com/hollis-labs/surface", "", fakeSurface, "")
					} else {
						err = mf.AddReplace("github.com/hollis-labs/substrate", "", fakeSubstrate, "")
					}
					if err != nil {
						t.Fatal(err)
					}
					raw, err := mf.Format()
					if err != nil {
						t.Fatal(err)
					}
					putSourceFile(t, tools, "go.mod", string(raw))
					putSourceFile(t, tools, "go.sum", string(beforeSum))
					marker := filepath.Join(root, layer+"-executed")
					t.Setenv("ENGINE_FLAGS_MARKER", marker)
					t.Setenv("GOFLAGS", "-mod=mod -modfile="+filepath.Join(tools, "go.mod"))
					// Also poison workspace selection; the deliberate app boundary must override it.
					work := filepath.Join(root, "tool.work")
					putSourceFile(t, root, "tool.work", "go 1.26.11\nuse ./fake-surface\n")
					t.Setenv("GOWORK", work)
					opts := Options{SkipSubstrate: pin == "v0.29.0" && layer == "surface"}
					if _, err := Generate(t.Context(), file, opts); err != nil {
						t.Fatalf("inherited tool graph affected app generation: %v", err)
					}
					if _, err := os.Stat(marker); !os.IsNotExist(err) {
						t.Fatalf("fake tool generator executed: %v", err)
					}
					if !bytes.Equal(read("go.mod"), beforeMod) || !bytes.Equal(read("go.sum"), beforeSum) {
						t.Fatal("generation changed app modfiles")
					}
					if !opts.SkipSubstrate && !bytes.Equal(read("cmd/demo/substrate_wiring.go"), expectedWiring) {
						t.Fatal("nested generator did not reproduce app wiring")
					}
					if !strings.Contains(string(read("cmd/demo/surface_wiring.go")), "example.com/app/modules/owned") {
						t.Fatal("app source selection lost")
					}
				})
			}
		})
	}
}
