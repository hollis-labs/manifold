package conformance

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"

	"github.com/hollis-labs/manifold/manifest"
)

func (c *checker) coreViews() ([]string, error) {
	if c.opts.CoreViews != nil {
		return c.opts.CoreViews, nil
	}
	if c.opts.Dir == "" {
		return nil, fmt.Errorf("app-selected SDK core views need an app checkout")
	}
	dir, err := c.opts.ModuleDir(filepath.Join(c.opts.Dir, c.goRoot), "github.com/hollis-labs/surface")
	if err != nil {
		return nil, err
	}
	file, err := manifest.SourcePath(dir, "core/internal/kernel/builtin.go")
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return parseCoreViews(raw)
}

// parseCoreViews supports the SDK's literal coreViews declaration. Computed slices or IDs
// remain unknown: conformance must not invent registrations by using its own SDK version.
func parseCoreViews(raw []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "builtin.go", raw, 0)
	if err != nil {
		return nil, err
	}
	// A literal initializer followed by assignments is not a static registration list.
	mutated := false
	ast.Inspect(file, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range assignment.Lhs {
			ast.Inspect(lhs, func(child ast.Node) bool {
				if name, ok := child.(*ast.Ident); ok && name.Name == "coreViews" {
					mutated = true
				}
				return true
			})
		}
		return true
	})
	if mutated {
		return nil, fmt.Errorf("coreViews is modified after declaration")
	}
	moduleAlias := "module"
	for _, imp := range file.Imports {
		if imp.Path.Value == `"github.com/hollis-labs/surface/module"` && imp.Name != nil {
			moduleAlias = imp.Name.Name
		}
	}
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if name.Name != "coreViews" {
					continue
				}
				if i >= len(vs.Values) {
					return nil, fmt.Errorf("coreViews has no literal initializer")
				}
				lit, ok := vs.Values[i].(*ast.CompositeLit)
				if !ok {
					return nil, fmt.Errorf("coreViews is not a literal slice")
				}
				typ, ok := lit.Type.(*ast.ArrayType)
				if !ok || typ.Len != nil {
					return nil, fmt.Errorf("coreViews is not a literal slice")
				}
				element, ok := typ.Elt.(*ast.SelectorExpr)
				if !ok || element.Sel.Name != "View" {
					return nil, fmt.Errorf("coreViews has an unsupported element type")
				}
				pkg, ok := element.X.(*ast.Ident)
				if !ok || pkg.Name != moduleAlias {
					return nil, fmt.Errorf("coreViews has an unsupported element type")
				}
				ids := []string{}
				for _, entry := range lit.Elts {
					view, ok := entry.(*ast.CompositeLit)
					if !ok {
						return nil, fmt.Errorf("coreViews contains a nonliteral view")
					}
					id := ""
					for _, field := range view.Elts {
						kv, ok := field.(*ast.KeyValueExpr)
						if !ok {
							return nil, fmt.Errorf("coreViews contains an unkeyed view")
						}
						key, ok := kv.Key.(*ast.Ident)
						if !ok || key.Name != "ID" {
							continue
						}
						str, ok := kv.Value.(*ast.BasicLit)
						if !ok || str.Kind != token.STRING {
							return nil, fmt.Errorf("coreViews contains a nonliteral ID")
						}
						id, err = strconv.Unquote(str.Value)
						if err != nil {
							return nil, err
						}
					}
					if id == "" {
						return nil, fmt.Errorf("coreViews contains a view without an ID")
					}
					ids = append(ids, id)
				}
				return ids, nil
			}
		}
	}
	return nil, fmt.Errorf("SDK builtin.go has no supported coreViews declaration")
}
