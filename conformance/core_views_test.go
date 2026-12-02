package conformance

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAppSelectedCoreViews(t *testing.T) {
	for _, tc := range []struct {
		name, views string
		want        string
	}{
		{"old SDK", `{ID:"surface.settings"},{ID:"surface.workflows"}`, OK},
		{"moved out of core", `{ID:"surface.settings"}`, Error},
		{"computed ID", `{ID:computedID}`, Warn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sdk := writeApp(t, memRepo{"core/internal/kernel/builtin.go": "package kernel\nimport \"github.com/hollis-labs/surface/module\"\nvar coreViews = []module.View{" + tc.views + "}\n"})
			root := writeApp(t, memRepo{"go.mod": "module example.com/app\ngo 1.26.11\n", "modules/owned/owned.go": `package owned
import "github.com/hollis-labs/surface/module"
type mod struct {module.Base}
func (*mod) Manifest() module.Manifest {return module.Manifest{ID:"owned"}}
`, "cmd/demo/manifold.yaml": `app: demo
home: surface.workflows
modules: {core: none, reason: no optional modules, sources: [], add: [owned]}
menu:
 items: [{view: surface.workflows}]
 pins: [{view: surface.workflows, icon: star, label: Workflows}]
dev_only: [surface.workflows]
`})
			opts := testOptions()
			opts.Dir, opts.CoreViews = root, nil
			opts.ModuleDir = func(gotRoot, module string) (string, error) {
				if gotRoot != root || module != "github.com/hollis-labs/surface" {
					t.Fatalf("wrong SDK authority %s %s", gotRoot, module)
				}
				return sdk, nil
			}
			rep := CheckDir(t.Context(), root, filepath.Join(root, "cmd/demo/manifold.yaml"), opts)
			if worst(rep, CheckViewsExist) != tc.want {
				t.Fatalf("%s", rep.Text())
			}
			if tc.want != OK {
				for _, field := range []string{"home", "menu.items", "menu.pins", "dev_only"} {
					if !strings.Contains(strings.Join(results(rep, CheckViewsExist), "\n"), field+":") {
						t.Fatalf("unchecked %s: %s", field, rep.Text())
					}
				}
			}
		})
	}
}

func TestCoreViewsUnsupportedFormsRemainUnknown(t *testing.T) {
	for _, expr := range []string{`buildViews()`, `append([]module.View{}, extra...)`, `[]module.View{{ID:dynamic}}`, `[]module.View{other}`, `[]module.View{{Title:"No ID"}}`} {
		_, err := parseCoreViews([]byte("package kernel\nvar coreViews = " + expr))
		if err == nil {
			t.Fatalf("computed coreViews accepted: %s", expr)
		}
	}
	if _, err := parseCoreViews([]byte(`package kernel
var coreViews = []module.View{{ID:"surface.settings"}}
func init() { coreViews = append(coreViews, extra...) }
`)); err == nil {
		t.Fatal("mutated core views treated as a static list")
	}
	ids, err := parseCoreViews([]byte("package kernel\nvar coreViews = []module.View{{Title:\"Nested\",ID:`surface.settings`, Render:build()}}"))
	if err != nil || !slices.Equal(ids, []string{"surface.settings"}) {
		t.Fatalf("literal IDs with computed unrelated fields: %v %v", ids, err)
	}
}

func TestUnknownCoreDoesNotInvalidateKnownModuleView(t *testing.T) {
	opts := testOptions()
	opts.CoreViews = nil
	opts.ModuleDir = func(string, string) (string, error) { return "", fmt.Errorf("unavailable SDK") }
	repo := goodApp()
	repo["cmd/desk/manifold.yaml"] = strings.ReplaceAll(repo["cmd/desk/manifold.yaml"], "dev_only: [surface.gallery]", "dev_only: [desk]")
	rep := Check(t.Context(), repo, "cmd/desk/manifold.yaml", opts)
	if worst(rep, CheckViewsKnown) != Warn || worst(rep, CheckViewsExist) != OK {
		t.Fatalf("%s", rep.Text())
	}
}
