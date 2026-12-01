package modsource

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const src = `package desk

import sm "github.com/hollis-labs/surface/module"

const prefix = "desk"

type mod struct{}

func (m *mod) Manifest() sm.Manifest {
	return sm.Manifest{
		ID: prefix, Title: "Desk",
		Views: append(append([]sm.View{{ID: prefix, Title: "Desk", Menu: true}}, itemViews()...), m.more()...),
		Store: &sm.Store{Migrations: migrations, Dir: "migrations"},
		Kinds: []sm.Kind{{Kind: prefix + ".item", View: "desk.item"}},
		Tools: []sm.Tool{{Name: "desk_list", Level: sm.LevelRead}},
	}
}

func itemViews() []sm.View { return []sm.View{{ID: "desk.item", Title: "Item", Multi: true}} }

func (m *mod) more() []sm.View { return []sm.View{{ID: "desk.more", Title: "More"}} }
`

func TestFromFiles(t *testing.T) {
	m, warn, err := FromFiles([]File{{Name: "desk.go", Src: []byte(src)}}, "example.com/desk/modules/desk")
	if err != nil || len(warn) != 0 {
		t.Fatalf("%v %v", err, warn)
	}
	var views []string
	for _, v := range m.Views {
		views = append(views, v.ID)
	}
	if m.ID != "desk" || !slices.Equal(views, []string{"desk", "desk.item", "desk.more"}) || !m.Views[0].Menu || !m.Views[1].Multi {
		t.Errorf("views: %+v", m.Views)
	}
	if !m.Store || !slices.Equal(m.Kinds, []string{"desk.item"}) || len(m.Tools) != 1 || m.Tools[0].Level != "read" {
		t.Errorf("module: %+v", m)
	}
	noStore := strings.Replace(src, `Store: &sm.Store{Migrations: migrations, Dir: "migrations"},`, "Store: nil,", 1)
	if m, _, _ := FromFiles([]File{{Name: "desk.go", Src: []byte(noStore)}}, ""); m.Store {
		t.Error("Store: nil read as a store")
	}
	opaque := strings.Replace(src, "Views: append(append([]sm.View{{ID: prefix, Title: \"Desk\", Menu: true}}, itemViews()...), m.more()...),", "Views: views(1),", 1)
	if _, warn, _ := FromFiles([]File{{Name: "desk.go", Src: []byte(opaque)}}, ""); len(warn) != 1 || !strings.HasPrefix(warn[0], "Views ") {
		t.Errorf("a call with arguments: %v", warn)
	}
	if _, _, err := FromFiles([]File{{Name: "x.go", Src: []byte("package x\n")}}, ""); err == nil {
		t.Error("no Manifest method: no error")
	}
}

// Manifold's own module builds its views with append; all of them are read.
func TestManifoldModule(t *testing.T) {
	dir := filepath.Join("..", "..", "modules", "manifold")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if IsSource(e.Name()) {
			names = append(names, e.Name())
		}
	}
	m, warn, err := FromDir(dir, names, "github.com/hollis-labs/manifold/modules/manifold")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range warn {
		if strings.HasPrefix(w, "Views") {
			t.Errorf("warning: %s", w)
		}
	}
	var views []string
	for _, v := range m.Views {
		views = append(views, v.ID)
	}
	for _, want := range []string{"manifold", "manifold.app", "manifold.catalog", "manifold.plan", "manifold.new"} {
		if !slices.Contains(views, want) {
			t.Errorf("views %v lack %s", views, want)
		}
	}
	if m.Store {
		t.Error("the manifold module declares no store")
	}
}
