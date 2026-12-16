package main

import (
	"go/ast"
	"go/token"
	"strings"
)

// A scope holds what tracesplit knows about the values of names in one
// top-level function, closures included. Analysis is by syntax only: no type
// checking, so it works without the module cache, and anything it can't
// follow counts as unknown and stays quiet.
type scope struct {
	pkg     *pkg
	file    *file
	fn      *ast.FuncDecl // nil for package level
	assigns map[string][]ast.Expr
}

// pkgInfo indexes a package for resolution.
type pkgInfo struct {
	p      *pkg
	vars   map[string][]valueAt // package-level vars
	fields map[string][]valueAt // struct fields set anywhere, by field name
	funcs  map[string][]funcAt  // functions and methods, by name
	scopes map[*ast.FuncDecl]*scope
}

type valueAt struct {
	e ast.Expr
	s *scope
}

type funcAt struct {
	d *ast.FuncDecl
	s *scope
}

func indexPkg(p *pkg) *pkgInfo {
	pi := &pkgInfo{p: p, vars: map[string][]valueAt{}, fields: map[string][]valueAt{},
		funcs: map[string][]funcAt{}, scopes: map[*ast.FuncDecl]*scope{}}
	for _, f := range p.files {
		top := &scope{pkg: p, file: f, assigns: map[string][]ast.Expr{}}
		for _, d := range f.ast.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, sp := range d.Specs {
					vs := sp.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if i < len(vs.Values) {
							pi.vars[n.Name] = append(pi.vars[n.Name], valueAt{vs.Values[i], top})
						} else if len(vs.Values) == 1 {
							pi.vars[n.Name] = append(pi.vars[n.Name], valueAt{vs.Values[0], top})
						}
					}
				}
				collectFields(d, top, pi)
			case *ast.FuncDecl:
				s := &scope{pkg: p, file: f, fn: d, assigns: map[string][]ast.Expr{}}
				pi.scopes[d] = s
				pi.funcs[d.Name.Name] = append(pi.funcs[d.Name.Name], funcAt{d, s})
				if d.Body != nil {
					collectAssigns(d.Body, s)
					collectFields(d.Body, s, pi)
				}
			}
		}
	}
	// Assignments to package-level names inside functions count as values
	// of those package vars too.
	for _, s := range pi.scopes {
		for name, es := range s.assigns {
			if _, ok := pi.vars[name]; ok {
				for _, e := range es {
					pi.vars[name] = append(pi.vars[name], valueAt{e, s})
				}
			}
		}
	}
	return pi
}

func exprKey(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if k := exprKey(e.X); k != "" {
			return k + "." + e.Sel.Name
		}
	case *ast.ParenExpr:
		return exprKey(e.X)
	case *ast.StarExpr:
		return exprKey(e.X)
	}
	return ""
}

func collectAssigns(body ast.Node, s *scope) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					if k := exprKey(l); k != "" && k != "_" {
						s.assigns[k] = append(s.assigns[k], n.Rhs[i])
					}
				}
			} else if len(n.Rhs) == 1 {
				// client, err := newClient(): the first result.
				if k := exprKey(n.Lhs[0]); k != "" && k != "_" {
					s.assigns[k] = append(s.assigns[k], n.Rhs[0])
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if i < len(n.Values) {
					s.assigns[name.Name] = append(s.assigns[name.Name], n.Values[i])
				} else if len(n.Values) == 1 {
					s.assigns[name.Name] = append(s.assigns[name.Name], n.Values[0])
				}
			}
		}
		return true
	})
}

// collectFields records Field: value in composite literals and x.Field = value
// assignments, so s.client can be followed to where client was set.
func collectFields(n ast.Node, s *scope, pi *pkgInfo) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			for _, el := range n.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok {
						pi.fields[id.Name] = append(pi.fields[id.Name], valueAt{kv.Value, s})
					}
				}
			}
		case *ast.AssignStmt:
			if len(n.Lhs) != len(n.Rhs) {
				return true
			}
			for i, l := range n.Lhs {
				if sel, ok := l.(*ast.SelectorExpr); ok {
					if _, isPkg := importOf(s, sel.X); !isPkg {
						pi.fields[sel.Sel.Name] = append(pi.fields[sel.Sel.Name], valueAt{n.Rhs[i], s})
					}
				}
			}
		}
		return true
	})
}

// importOf returns the import path when e is a package name in s's file.
func importOf(s *scope, e ast.Expr) (string, bool) {
	id, ok := e.(*ast.Ident)
	if !ok {
		return "", false
	}
	if s.fn != nil {
		// A local variable with the same name shadows the package.
		if _, local := s.assigns[id.Name]; local {
			return "", false
		}
	}
	p, ok := s.file.imports[id.Name]
	return p, ok
}

// pkgFunc returns the import path and name when e is pkg.Name.
func pkgFunc(s *scope, e ast.Expr) (string, string, bool) {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return "", "", false
	}
	path, ok := importOf(s, sel.X)
	if !ok {
		return "", "", false
	}
	return path, sel.Sel.Name, true
}

func isPkgSel(s *scope, e ast.Expr, path string, names ...string) bool {
	p, n, ok := pkgFunc(s, e)
	if !ok || p != path {
		return false
	}
	for _, want := range names {
		if n == want {
			return true
		}
	}
	return false
}

// isCallTo reports whether e is a call to path.name for one of names.
func isCallTo(s *scope, e ast.Expr, path string, names ...string) bool {
	c, ok := unparen(e).(*ast.CallExpr)
	return ok && isPkgSel(s, c.Fun, path, names...)
}

func unparen(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return e
			}
			e = x.X
		case *ast.StarExpr:
			e = x.X
		default:
			return e
		}
	}
}

// mentionsInstr reports whether e refers to a tracing instrumentation
// package anywhere inside it, without following names.
func mentionsInstr(s *scope, e ast.Node) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if found {
			return false
		}
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if p, ok := importOf(s, sel.X); ok && instrumentation(p) {
				found = true
			}
		}
		return true
	})
	return found
}

// hasTraceParam reports whether a function has a named parameter of type
// context.Context or *http.Request, which carry the caller's trace.
func hasTraceParam(s *scope, ft *ast.FuncType) bool {
	if ft == nil || ft.Params == nil {
		return false
	}
	for _, f := range ft.Params.List {
		named := len(f.Names) == 0
		for _, n := range f.Names {
			if n.Name != "_" {
				named = true
			}
		}
		if !named && len(f.Names) > 0 {
			continue
		}
		t := f.Type
		if st, ok := t.(*ast.StarExpr); ok {
			if isPkgSel(s, st.X, pathHTTP, "Request") {
				return len(f.Names) > 0
			}
		}
		if isPkgSel(s, t, pathContext, "Context") {
			return len(f.Names) > 0
		}
		// Framework contexts that carry the request: gin.Context, echo.Context.
		if st, ok := t.(*ast.StarExpr); ok {
			if p, n, ok := pkgFunc(s, st.X); ok && n == "Context" && strings.Contains(p, "gin-gonic/gin") {
				return len(f.Names) > 0
			}
		}
		if p, n, ok := pkgFunc(s, t); ok && n == "Context" && strings.Contains(p, "labstack/echo") {
			return len(f.Names) > 0
		}
	}
	return false
}
