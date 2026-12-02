// Package modlist reads the app-selected collection envelope and inspects its registered
// Go packages. It runs `go list`, so it is for the generator and its tests only.
package modlist

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hollis-labs/manifold/internal/modulecatalog"
	"github.com/hollis-labs/manifold/manifest"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Pattern is the collection package tree, used only for dependency inspection.
const Pattern = "github.com/hollis-labs/manifold-modules/modules/..."

// ModulePath is the import path of Surface's module contract.
const ModulePath = "github.com/hollis-labs/surface/module"

// Package is one package that registers a Surface module.
type Package struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	// Importable is false when the package cannot be built in this module (a dependency
	// missing from go.sum, cgo, ...). Why says what went wrong.
	Importable bool
	Why        string
}

// List lists the packages that register a Surface module, sorted by import path. A package is
// importable when it and every package it needs build here: no go list error, and every
// module it needs is one go.mod requires (Go's module graph pruning makes a package of this
// module that imports it need that, so `go build` would ask for a go.mod change).
func List() ([]Package, error) {
	required, err := goModRequires()
	if err != nil {
		return nil, err
	}
	modOf, err := depModules()
	if err != nil {
		return nil, err
	}
	collection, err := Collection()
	if err != nil {
		return nil, err
	}
	args := []string{"list", "-e", "-json"}
	for _, m := range collection.Modules {
		args = append(args, m.Package)
	}
	out, err := run("go", args...)
	if err != nil {
		return nil, err
	}
	var pkgs []Package
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p struct {
			ImportPath string
			Dir        string
			GoFiles    []string
			Deps       []string
			Error      *struct{ Err string }
			DepsErrors []struct{ Err string }
		}
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		reg, err := registers(p.Dir, p.GoFiles)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.ImportPath, err)
		}
		if !reg {
			continue
		}
		pkg := Package{ImportPath: p.ImportPath, Dir: p.Dir, GoFiles: p.GoFiles, Importable: true}
		var missing []string
		for _, d := range p.Deps {
			if m := modOf[d]; m != "" && !required[m] && !slices.Contains(missing, m) {
				missing = append(missing, m)
			}
		}
		sort.Strings(missing)
		switch {
		case p.Error != nil:
			pkg.Importable, pkg.Why = false, firstLine(p.Error.Err)
		case len(p.DepsErrors) > 0:
			pkg.Importable, pkg.Why = false, firstLine(p.DepsErrors[0].Err)
		case len(missing) > 0:
			pkg.Importable, pkg.Why = false, "needs modules go.mod does not require: "+strings.Join(missing, ", ")
		}
		pkgs = append(pkgs, pkg)
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].ImportPath < pkgs[j].ImportPath })
	return pkgs, nil
}

func run(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// goModRequires are the modules go.mod names: the main module and every require.
func goModRequires() (map[string]bool, error) {
	out, err := run("go", "mod", "edit", "-json")
	if err != nil {
		return nil, err
	}
	var gm struct {
		Module  struct{ Path string }
		Require []struct{ Path string }
	}
	if err := json.Unmarshal(out, &gm); err != nil {
		return nil, fmt.Errorf("go mod edit -json: %w", err)
	}
	req := map[string]bool{gm.Module.Path: true}
	for _, r := range gm.Require {
		req[r.Path] = true
	}
	return req, nil
}

// depModules maps every package the module packages need to the module providing it ("" for
// the standard library).
func depModules() (map[string]string, error) {
	out, err := run("go", "list", "-e", "-deps", "-f", "{{.ImportPath}}\t{{with .Module}}{{.Path}}{{end}}", Pattern)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if p, mod, ok := strings.Cut(line, "\t"); ok {
			m[p] = mod
		}
	}
	return m, nil
}

// Collection reads the producer's generated catalog from this checkout's selected graph.
func Collection() (*modulecatalog.ModulesFile, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		up := filepath.Dir(root)
		if up == root {
			return nil, fmt.Errorf("no go.mod")
		}
		root = up
	}
	dir, err := manifest.GoListDir(root, manifest.Collection.Module)
	if err != nil {
		return nil, err
	}
	return manifest.LoadCollection(dir, manifest.Collection)
}

// posRe is the "file.go:line:col: " an error from go list starts with: a path on this machine.
var posRe = regexp.MustCompile(`^\S+\.go:\d+:\d+: `)

// firstLine is the first line of a go list error, without the file position (no local paths
// go into generated files).
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSuffix(posRe.ReplaceAllString(s, ""), "; to add:")
}

// registers reports whether the package's files call module.Register.
func registers(dir string, files []string) (bool, error) {
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return false, err
		}
		alias := ImportName(f, ModulePath)
		if alias == "" {
			continue
		}
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || found {
				return !found
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Register" {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == alias {
					found = true
				}
			}
			return !found
		})
		if found {
			return true, nil
		}
	}
	return false, nil
}

// ImportName is the name path is imported under in f, or "" when f does not import it.
func ImportName(f *ast.File, path string) string {
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if p != path {
			continue
		}
		if im.Name != nil {
			return im.Name.Name
		}
		return filepath.Base(p)
	}
	return ""
}

// ImportsFile is the Go source of the generator's blank imports: every importable package,
// and the others named so the generator reads their source instead.
func ImportsFile(pkgs []Package) []byte {
	var b bytes.Buffer
	b.WriteString("// Code generated by internal/catalogen/importsgen; DO NOT EDIT.\n\npackage main\n\n")
	var bad []Package
	b.WriteString("import (\n")
	for _, p := range pkgs {
		if p.Importable {
			fmt.Fprintf(&b, "\t_ %q\n", p.ImportPath)
		} else {
			bad = append(bad, p)
		}
	}
	b.WriteString(")\n\n")
	b.WriteString("// unimportable are the module packages that cannot be built in this Go module; their\n")
	b.WriteString("// manifests are read from source.\n")
	b.WriteString("var unimportable = map[string]string{\n")
	for _, p := range bad {
		fmt.Fprintf(&b, "\t%q: %q,\n", p.ImportPath, p.Why)
	}
	b.WriteString("}\n")
	src, err := format.Source(b.Bytes())
	if err != nil {
		panic(fmt.Sprintf("modlist: the imports file does not parse: %v", err)) // a bug here, not in the input
	}
	return src
}
