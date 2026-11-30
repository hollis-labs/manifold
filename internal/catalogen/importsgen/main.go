// Command importsgen writes internal/catalogen/imports_gen.go: a blank import of every Surface
// module package go.mod's Surface can build here, and the names of the others. It is the first
// of catalog's two go:generate steps; catalogen, built with those imports, is the second.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/hollis-labs/manifold/internal/catalogen/modlist"
)

func main() {
	out := flag.String("o", "imports_gen.go", "the file to write")
	flag.Parse()
	pkgs, err := modlist.List()
	if err != nil {
		fmt.Fprintln(os.Stderr, "importsgen:", err)
		os.Exit(1)
	}
	for _, p := range pkgs {
		if !p.Importable {
			fmt.Fprintf(os.Stderr, "importsgen: %s cannot be built here (%s); catalogen reads its source\n", p.ImportPath, p.Why)
		}
	}
	if err := os.WriteFile(*out, modlist.ImportsFile(pkgs), 0o644); err != nil { //nolint:gosec // a source file
		fmt.Fprintln(os.Stderr, "importsgen:", err)
		os.Exit(1)
	}
}
