package main

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/internal/catalogen/modlist"
	"github.com/hollis-labs/manifold/internal/modsource"
)

// The embedded catalog/collection_modules.json is what catalogen writes now, from the Surface
// go.mod pins. When this fails after moving Surface: go generate ./catalog, and commit.
func TestGeneratedIsCurrent(t *testing.T) {
	got, _, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if want := catalog.SurfaceModulesJSON(); !bytes.Equal(got, want) {
		t.Fatalf("catalog/collection_modules.json is out of date: run go generate ./catalog and commit it (generated %d bytes, embedded %d)", len(got), len(want))
	}
	mods, version, err := catalog.SurfaceModules()
	if err != nil || version == "" || len(mods) == 0 {
		t.Fatalf("embedded: %d modules at %q, %v", len(mods), version, err)
	}
}

// imports_gen.go imports every module package that builds here and names the others.
func TestImportsAreCurrent(t *testing.T) {
	pkgs, err := modlist.List()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("imports_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if want := modlist.ImportsFile(pkgs); !bytes.Equal(got, want) {
		t.Fatalf("imports_gen.go is out of date: run go generate ./catalog and commit it\nwant:\n%s", want)
	}
}

// Reading a manifest from source gives what the module registers, for every module whose
// manifest is all literals: the fallback is checked against the real thing.
func TestSourceMatchesRegistry(t *testing.T) {
	pkgs, err := modlist.List()
	if err != nil {
		t.Fatal(err)
	}
	reg := fromRegistry()
	checked := 0
	for _, p := range pkgs {
		if !p.Importable {
			continue
		}
		want := reg[p.ImportPath]
		got, warn, err := fromSource(p)
		if err != nil || len(warn) > 0 || len(want) != 1 {
			continue // not all literals: the registry is the only source for it
		}
		checked++
		if !reflect.DeepEqual(got, want[0]) {
			t.Errorf("%s: from source\n%+v\nregistered\n%+v", p.ImportPath, got, want[0])
		}
	}
	if checked < 5 {
		t.Errorf("only %d modules could be checked from source", checked)
	}
	t.Logf("%d modules read from source match the registry", checked)
}

func TestLevel(t *testing.T) {
	for in, want := range map[string]string{"read": "read", "act": "act", "write": "write", "confirm": "confirm", "": "write", "bogus": "write"} {
		if got := modsource.Level(in); got != want {
			t.Errorf("Level(%q) = %q, want %q", in, got, want)
		}
	}
}
