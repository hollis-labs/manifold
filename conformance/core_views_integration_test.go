//go:build integration

package conformance

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A candidate checkout is optional and supplied explicitly; it is not a published SDK pin.
// The test checks view validation behavior using actual builtin source, never app execution.
func TestCoreViewAuthorityRealSources(t *testing.T) {
	for _, pin := range []string{"v0.28.1", "v0.28.9", "v0.29.0"} {
		t.Run(pin, func(t *testing.T) {
			root := writeApp(t, memRepo{"go.mod": "module example.com/inspection\ngo 1.26.11\n"})
			c := exec.Command("go", "mod", "download", "-json", "github.com/hollis-labs/surface@"+pin)
			c.Dir, c.Env = root, append(os.Environ(), "GOWORK=off", "GOFLAGS=")
			raw, err := c.CombinedOutput()
			if err != nil {
				t.Fatalf("download real SDK: %s %v", raw, err)
			}
			var download struct{ Dir string }
			if err := json.Unmarshal(raw, &download); err != nil {
				t.Fatal(err)
			}
			want := OK
			if pin == "v0.29.0" {
				want = Error
			}
			checkCoreSource(t, download.Dir, want)
		})
	}
	t.Run("candidate source with optional workflows", func(t *testing.T) {
		sdk := os.Getenv("MANIFOLD_REVIEW_SDK_DIR")
		if sdk == "" {
			t.Skip("set MANIFOLD_REVIEW_SDK_DIR to an explicitly selected candidate SDK checkout")
		}
		checkCoreSource(t, sdk, Error)
	})
}

func checkCoreSource(t *testing.T, sdk, want string) {
	t.Helper()
	root := writeApp(t, memRepo{
		"go.mod": "module example.com/app\ngo 1.26.11\n",
		"cmd/demo/manifold.yaml": `app: demo
home: surface.workflows
modules: {core: none, reason: only the app module, sources: [], add: [owned]}
`,
		"modules/owned/owned.go": `package owned
import "github.com/hollis-labs/surface/module"
type mod struct {module.Base}
func (*mod) Manifest() module.Manifest {return module.Manifest{ID:"owned"}}
`,
	})
	opts := testOptions()
	opts.Dir, opts.CoreViews = root, nil
	opts.ModuleDir = func(gotRoot, module string) (string, error) {
		if gotRoot != root || module != "github.com/hollis-labs/surface" {
			t.Fatalf("wrong source %s %s", gotRoot, module)
		}
		return sdk, nil
	}
	rep := CheckDir(t.Context(), root, filepath.Join(root, "cmd/demo/manifold.yaml"), opts)
	if worst(rep, CheckViewsKnown) != OK || worst(rep, CheckViewsExist) != want {
		t.Fatalf("%s", rep.Text())
	}
	t.Logf("app-selected SDK %s: surface.workflows validation %s", filepath.Base(sdk), want)
	// When an optional module contributes the moved view, the same app manifest is valid.
	p := filepath.Join(root, "modules/owned/owned.go")
	raw := []byte(`package owned
import "github.com/hollis-labs/surface/module"
type mod struct {module.Base}
func (*mod) Manifest() module.Manifest {return module.Manifest{ID:"owned",Views:[]module.View{{ID:"surface.workflows"}}}}
`)
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	rep = CheckDir(t.Context(), root, filepath.Join(root, "cmd/demo/manifold.yaml"), opts)
	if worst(rep, CheckViewsExist) != OK {
		t.Fatalf("contributed view rejected: %s", rep.Text())
	}
}
