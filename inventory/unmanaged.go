package inventory

import (
	"context"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// SurfaceAppPackage is the package a Surface app's main package imports to run.
const SurfaceAppPackage = surfaceGoModule + "/app"

// surfacePagePackage is the page package every Surface app's page depends on.
const surfacePagePackage = "@hollis-labs/surface-page"

// maxMainFiles bounds how many Go files DetectUnmanaged reads to find a main package that
// imports Surface's app package: main.go files anywhere, then the .go files of cmd/<name>/.
const maxMainFiles = 24

// ReadFunc reads one file of a repository by its path.
type ReadFunc func(ctx context.Context, path string) ([]byte, error)

// DetectUnmanaged says why a repository with no manifest looks like a Manifold app, from its
// file list and the files it reads. No reason means it does not. The signs are Surface's, and
// any of them is enough:
//
//   - a go.mod requires github.com/hollis-labs/surface, and a main package (a main.go, or a .go
//     file directly in cmd/<name>/) imports github.com/hollis-labs/surface/app;
//   - a .folio.yaml was rendered from a Surface or Manifold preset (an id starting surface- or
//     manifold-);
//   - a package.json depends on @hollis-labs/surface-page.
//
// A fleet-deploy/v1 deploy.yaml is supporting evidence only: it is listed after a sign, never
// alone, because ordinary services are deployed the same way.
//
// Directories the scan skips (node_modules, vendor, testdata, Surface's presets) are skipped
// here too. A file that cannot be read is not a sign; its error is returned among errs.
func DetectUnmanaged(ctx context.Context, paths []string, read ReadFunc) (reasons, errs []string) {
	var goMods, folios, deploys, pkgs, mains, cmdGo []string
	for _, p := range paths {
		if skipped(p) {
			continue
		}
		switch base := path.Base(p); {
		case base == "go.mod":
			goMods = append(goMods, p)
		case base == ".folio.yaml":
			folios = append(folios, p)
		case base == "deploy.yaml":
			deploys = append(deploys, p)
		case base == "package.json":
			pkgs = append(pkgs, p)
		case base == "main.go":
			mains = append(mains, p)
		case strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, "_test.go"):
			if d := path.Dir(p); path.Dir(d) == "cmd" {
				cmdGo = append(cmdGo, p)
			}
		}
	}
	for _, l := range [][]string{goMods, folios, deploys, pkgs, mains, cmdGo} {
		sort.Strings(l)
	}
	fail := func(err error) { errs = append(errs, err.Error()) }

	// Surface in a go.mod, and a main package that runs a Surface app.
	var requires []string
	for _, p := range goMods {
		raw, err := read(ctx, p)
		if err != nil {
			fail(err)
			continue
		}
		g, err := ParseGoMod(raw)
		if err != nil {
			continue
		}
		if g.Surface != "" {
			requires = append(requires, p+" requires "+surfaceGoModule+" "+g.Surface)
		}
	}
	if len(requires) > 0 {
		candidates := append(append([]string{}, mains...), cmdGo...)
		if len(candidates) > maxMainFiles {
			candidates = candidates[:maxMainFiles]
		}
		for _, p := range candidates {
			raw, err := read(ctx, p)
			if err != nil {
				fail(err)
				continue
			}
			if mainImports(raw, SurfaceAppPackage) {
				reasons = append(reasons, requires[0]+", and "+p+" (package main) imports "+SurfaceAppPackage)
				break
			}
		}
	}

	for _, p := range folios {
		raw, err := read(ctx, p)
		if err != nil {
			fail(err)
			continue
		}
		var f struct {
			Presets []struct {
				ID string `yaml:"id"`
			} `yaml:"presets"`
		}
		if yaml.Unmarshal(raw, &f) != nil {
			continue
		}
		for _, pr := range f.Presets {
			if strings.HasPrefix(pr.ID, "surface-") || strings.HasPrefix(pr.ID, "manifold-") {
				reasons = append(reasons, p+" was rendered from the "+pr.ID+" preset")
				break
			}
		}
	}

	for _, p := range pkgs {
		raw, err := read(ctx, p)
		if err != nil {
			fail(err)
			continue
		}
		pins, err := ParsePackageJSON(p, raw)
		if err != nil {
			continue
		}
		for _, pin := range pins {
			if pin.Package == surfacePagePackage {
				reasons = append(reasons, p+" depends on "+surfacePagePackage+" "+pin.Spec)
				break
			}
		}
	}

	// Supporting evidence, read only once a sign is found.
	if len(reasons) == 0 {
		return nil, errs
	}
	for _, p := range deploys {
		raw, err := read(ctx, p)
		if err != nil {
			fail(err)
			continue
		}
		var d struct {
			Schema string `yaml:"schema"`
		}
		if yaml.Unmarshal(raw, &d) == nil && d.Schema == "fleet-deploy/v1" {
			reasons = append(reasons, "and it is deployed: "+p+" is a fleet-deploy/v1 descriptor")
		}
	}
	return reasons, errs
}

// mainImports reports whether the Go source is package main and imports pkg.
func mainImports(src []byte, pkg string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", src, parser.ImportsOnly)
	if err != nil || f.Name == nil || f.Name.Name != "main" {
		return false
	}
	for _, im := range f.Imports {
		if p, err := strconv.Unquote(im.Path.Value); err == nil && p == pkg {
			return true
		}
	}
	return false
}
