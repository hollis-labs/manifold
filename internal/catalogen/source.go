package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"

	"github.com/hollis-labs/manifold/catalog"
	"github.com/hollis-labs/manifold/internal/catalogen/modlist"
)

// fromSource reads a module's manifest from its source, for a package that cannot be built
// here: the composite literal its Manifest method returns, with string constants of the
// package resolved. What is not a literal (a field built by a call, a string from a function)
// is left out and named in the warnings.
func fromSource(p modlist.Package) (catalog.Module, []string, error) {
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range p.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return catalog.Module{}, nil, err
		}
		files = append(files, f)
	}
	e := &evaluator{consts: constants(files), funcs: map[string]*ast.FuncDecl{}}
	for _, f := range files {
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				e.funcs[fn.Name.Name] = fn
			}
		}
	}
	for _, f := range files {
		alias := modlist.ImportName(f, modlist.ModulePath)
		if alias == "" {
			continue
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name != "Manifest" || fn.Body == nil || !returnsManifest(fn, alias) {
				continue
			}
			lit := returnedLiteral(fn)
			if lit == nil {
				return catalog.Module{}, nil, errors.New("Manifest does not return a composite literal")
			}
			e.alias = alias
			m := e.manifest(lit, p.ImportPath)
			if m.ID == "" {
				return catalog.Module{}, e.warn, errors.New("the manifest's ID could not be read")
			}
			return m, e.warn, nil
		}
	}
	return catalog.Module{}, nil, errors.New("no Manifest method returning module.Manifest")
}

func returnsManifest(fn *ast.FuncDecl, alias string) bool {
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return false
	}
	sel, ok := fn.Type.Results.List[0].Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Manifest" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == alias
}

// returnedLiteral is the composite literal the method's last top-level return gives.
func returnedLiteral(fn *ast.FuncDecl) *ast.CompositeLit {
	for i := len(fn.Body.List) - 1; i >= 0; i-- {
		if r, ok := fn.Body.List[i].(*ast.ReturnStmt); ok && len(r.Results) == 1 {
			lit, _ := r.Results[0].(*ast.CompositeLit)
			return lit
		}
	}
	return nil
}

// constants are the package's string constants that are literals or sums of them.
func constants(files []*ast.File) map[string]string {
	consts := map[string]string{}
	type pending struct {
		name string
		x    ast.Expr
	}
	var todo []pending
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, s := range g.Specs {
				vs := s.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if i < len(vs.Values) {
						todo = append(todo, pending{n.Name, vs.Values[i]})
					}
				}
			}
		}
	}
	e := &evaluator{consts: consts}
	for changed := true; changed; {
		changed = false
		for _, p := range todo {
			if _, done := consts[p.name]; done {
				continue
			}
			if v, ok := e.str(p.x); ok {
				consts[p.name], changed = v, true
			}
		}
	}
	return consts
}

type evaluator struct {
	consts map[string]string
	// funcs are the package's functions and methods by name, to follow a field written as a
	// call (Tools: m.tools()) to the literal the function returns.
	funcs map[string]*ast.FuncDecl
	alias string
	warn  []string
}

func (e *evaluator) str(x ast.Expr) (string, bool) {
	switch x := x.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, err := strconv.Unquote(x.Value)
			return s, err == nil
		}
	case *ast.Ident:
		s, ok := e.consts[x.Name]
		return s, ok
	case *ast.ParenExpr:
		return e.str(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			a, ok1 := e.str(x.X)
			b, ok2 := e.str(x.Y)
			return a + b, ok1 && ok2
		}
	}
	return "", false
}

func (e *evaluator) boolean(x ast.Expr) (bool, bool) {
	if id, ok := x.(*ast.Ident); ok && (id.Name == "true" || id.Name == "false") {
		return id.Name == "true", true
	}
	return false, false
}

// levels are module's Level constants.
var levels = map[string]string{"LevelRead": "read", "LevelAct": "act", "LevelWrite": "write", "LevelConfirm": "confirm"}

func (e *evaluator) level(x ast.Expr) (string, bool) {
	if sel, ok := x.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == e.alias {
			l, ok := levels[sel.Sel.Name]
			return l, ok
		}
		return "", false
	}
	return e.str(x)
}

// called is the literal a call without arguments returns (f() or m.f()), when the function
// is the package's and ends by returning one.
func (e *evaluator) called(x ast.Expr) *ast.CompositeLit {
	call, ok := x.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return nil
	}
	var name string
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		name = fn.Name
	case *ast.SelectorExpr:
		if _, ok := fn.X.(*ast.Ident); ok {
			name = fn.Sel.Name
		}
	}
	if fd, ok := e.funcs[name]; ok {
		return returnedLiteral(fd)
	}
	return nil
}

// fields are a composite literal's keyed fields.
func fields(lit *ast.CompositeLit) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			if k, ok := kv.Key.(*ast.Ident); ok {
				out[k.Name] = kv.Value
			}
		}
	}
	return out
}

func (e *evaluator) field(where string, f map[string]ast.Expr, name string) string {
	x, ok := f[name]
	if !ok {
		return ""
	}
	s, ok := e.str(x)
	if !ok {
		e.warn = append(e.warn, fmt.Sprintf("%s.%s is not a constant string; left empty", where, name))
	}
	return s
}

func (e *evaluator) flag(where string, f map[string]ast.Expr, name string) bool {
	x, ok := f[name]
	if !ok {
		return false
	}
	b, ok := e.boolean(x)
	if !ok {
		e.warn = append(e.warn, fmt.Sprintf("%s.%s is not a constant bool; read as false", where, name))
	}
	return b
}

// elements are the composite literals of a slice field's literal.
func (e *evaluator) elements(f map[string]ast.Expr, name string) []map[string]ast.Expr {
	x, ok := f[name]
	if !ok {
		return nil
	}
	lit, ok := x.(*ast.CompositeLit)
	if !ok {
		lit = e.called(x)
	}
	if lit == nil {
		e.warn = append(e.warn, name+" is not a literal; left out")
		return nil
	}
	var out []map[string]ast.Expr
	for i, el := range lit.Elts {
		if u, ok := el.(*ast.UnaryExpr); ok && u.Op == token.AND {
			el = u.X
		}
		c, ok := el.(*ast.CompositeLit)
		if !ok {
			e.warn = append(e.warn, fmt.Sprintf("%s[%d] is not a literal; left out", name, i))
			continue
		}
		out = append(out, fields(c))
	}
	return out
}

func (e *evaluator) manifest(lit *ast.CompositeLit, pkg string) catalog.Module {
	f := fields(lit)
	m := newModule(e.field("Manifest", f, "ID"), e.field("Manifest", f, "Title"), e.field("Manifest", f, "About"), pkg)
	for i, v := range e.elements(f, "Views") {
		w := fmt.Sprintf("Views[%d]", i)
		m.Views = append(m.Views, catalog.View{ID: e.field(w, v, "ID"), Title: e.field(w, v, "Title"), Menu: e.flag(w, v, "Menu"), Multi: e.flag(w, v, "Multi")})
	}
	for i, c := range e.elements(f, "Commands") {
		w := fmt.Sprintf("Commands[%d]", i)
		m.Commands = append(m.Commands, catalog.Command{ID: e.field(w, c, "ID"), Title: e.field(w, c, "Title")})
	}
	for i, t := range e.elements(f, "Tools") {
		w := fmt.Sprintf("Tools[%d]", i)
		lvl := ""
		if x, ok := t["Level"]; ok {
			var good bool
			if lvl, good = e.level(x); !good {
				e.warn = append(e.warn, w+".Level is not a constant; read as write")
			}
		}
		m.Tools = append(m.Tools, catalog.Tool{Name: e.field(w, t, "Name"), Level: level(lvl), Description: e.field(w, t, "Description")})
	}
	for i, s := range e.elements(f, "Settings") {
		w := fmt.Sprintf("Settings[%d]", i)
		m.Settings = append(m.Settings, catalog.Setting{Key: e.field(w, s, "Key"), Title: e.field(w, s, "Title")})
	}
	return m
}
