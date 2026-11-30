// Command catalogen writes catalog/surface_modules.json: every Surface module at the version
// go.mod pins, with its views, commands, tools and settings, sorted by id.
//
// It blank-imports every module package (imports_gen.go, written by importsgen) and reads the
// manifests they register. A package that cannot be built in this Go module is read from its
// source instead. Run both through `go generate ./catalog`. It is never linked into the app:
// only the JSON it writes is (catalog embeds it).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"reflect"
	"sort"

	"github.com/hollis-labs/surface/module"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/internal/catalogen/modlist"
)

func main() {
	out := flag.String("o", "surface_modules.json", "the file to write")
	flag.Parse()
	b, warnings, err := Generate()
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, "catalogen:", w)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "catalogen:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil { //nolint:gosec // a generated source file
		fmt.Fprintln(os.Stderr, "catalogen:", err)
		os.Exit(1)
	}
}

// Generate is the file's content, and what could not be read exactly.
func Generate() ([]byte, []string, error) {
	version, err := modlist.SurfaceVersion()
	if err != nil {
		return nil, nil, err
	}
	pkgs, err := modlist.List()
	if err != nil {
		return nil, nil, err
	}
	reg := fromRegistry()
	var warnings []string
	var mods []catalog.Module
	for _, p := range pkgs {
		if !p.Importable {
			if _, ok := unimportable[p.ImportPath]; !ok {
				return nil, nil, fmt.Errorf("%s cannot be built here but imports_gen.go does not say so: run go generate ./catalog", p.ImportPath)
			}
			m, warn, err := fromSource(p)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", p.ImportPath, err)
			}
			warnings = append(warnings, fmt.Sprintf("%s: read from source (%s)", p.ImportPath, p.Why))
			for _, w := range warn {
				warnings = append(warnings, p.ImportPath+": "+w)
			}
			mods = append(mods, m)
			continue
		}
		got, ok := reg[p.ImportPath]
		if !ok {
			return nil, nil, fmt.Errorf("%s registers a module but is not imported: run go generate ./catalog", p.ImportPath)
		}
		mods = append(mods, got...)
		delete(reg, p.ImportPath)
	}
	for path := range reg {
		return nil, nil, fmt.Errorf("%s is imported but go list no longer finds it: run go generate ./catalog", path)
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].ID < mods[j].ID })
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(catalog.ModulesFile{Surface: version, Modules: mods}); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), warnings, nil
}

// fromRegistry is every registered module, by the package that registers it.
func fromRegistry() map[string][]catalog.Module {
	out := map[string][]catalog.Module{}
	for _, id := range module.Registered() {
		m, _ := module.Lookup(id)
		t := reflect.TypeOf(m)
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		out[t.PkgPath()] = append(out[t.PkgPath()], fromManifest(m.Manifest(), t.PkgPath()))
	}
	return out
}

func fromManifest(man module.Manifest, pkg string) catalog.Module {
	m := newModule(man.ID, man.Title, man.About, pkg)
	for _, v := range man.Views {
		m.Views = append(m.Views, catalog.View{ID: v.ID, Title: v.Title, Menu: v.Menu, Multi: v.Multi})
	}
	for _, c := range man.Commands {
		m.Commands = append(m.Commands, catalog.Command{ID: c.ID, Title: c.Title})
	}
	for _, t := range man.Tools {
		m.Tools = append(m.Tools, catalog.Tool{Name: t.Name, Level: level(string(t.Level)), Description: t.Description})
	}
	for _, s := range man.Settings {
		m.Settings = append(m.Settings, catalog.Setting{Key: s.Key, Title: s.Title})
	}
	return m
}

func newModule(id, title, about, pkg string) catalog.Module {
	return catalog.Module{
		ID: id, Title: title, About: about, Package: pkg,
		Views: []catalog.View{}, Commands: []catalog.Command{}, Tools: []catalog.Tool{}, Settings: []catalog.Setting{},
	}
}

// level is the level in force: Surface treats an empty or unknown one as write.
func level(l string) string {
	switch module.Level(l) {
	case module.LevelRead, module.LevelAct, module.LevelWrite, module.LevelConfirm:
		return l
	}
	return string(module.LevelWrite)
}
