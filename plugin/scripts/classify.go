package main

import (
	"go/ast"
	"go/token"
)

type state int

const (
	unknown state = iota
	plain
	instr
)

func combine(states []state) state {
	if len(states) == 0 {
		return unknown
	}
	all := plain
	for _, st := range states {
		if st == instr {
			return instr
		}
		if st == unknown {
			all = unknown
		}
	}
	return all
}

type kind int

const (
	kTransport kind = iota
	kHandler
	kOptions
)

// prog is one main package and everything in the tree it imports.
type prog struct {
	main  *pkg
	reach []string
	infos map[string]*pkgInfo
	t     *tree

	defaultTransport state // after any assignment to http.DefaultTransport
	defaultClient    state // http.DefaultClient's transport
	manualExtract    bool  // the program extracts trace headers itself
	live             map[*ast.FuncDecl]bool
}

type classifier struct {
	pr      *prog
	depth   int
	visited map[ast.Expr]bool
}

func (pr *prog) classify(e ast.Expr, s *scope, k kind) state {
	c := &classifier{pr: pr, visited: map[ast.Expr]bool{}}
	return c.expr(e, s, k)
}

func (c *classifier) expr(e ast.Expr, s *scope, k kind) state {
	if e == nil {
		return unknown
	}
	if c.visited[e] || c.depth > 6 {
		return unknown
	}
	c.visited[e] = true
	c.depth++
	defer func() { c.depth-- }()

	if mentionsInstr(s, e) {
		return instr
	}
	e = unparen(e)
	switch x := e.(type) {
	case *ast.Ident:
		if x.Name == "nil" {
			if k == kHandler {
				return c.defaultMux(s)
			}
			return plain
		}
		return c.name(x.Name, s, k)
	case *ast.SelectorExpr:
		if path, name, ok := pkgFunc(s, x); ok {
			switch {
			case path == pathHTTP && name == "DefaultTransport" && k == kTransport:
				return c.pr.defaultTransport
			case path == pathHTTP && name == "DefaultServeMux" && k == kHandler:
				return c.defaultMux(s)
			}
			if pi := c.pr.infos[path]; pi != nil {
				var sts []state
				for _, v := range pi.vars[name] {
					sts = append(sts, c.expr(v.e, v.s, k))
				}
				return combine(sts)
			}
			return unknown
		}
		key := exprKey(x)
		var sts []state
		if key != "" {
			for _, v := range s.assigns[key] {
				sts = append(sts, c.expr(v, s, k))
			}
		}
		if len(sts) == 0 {
			if pi := c.pr.infos[s.pkg.importPath]; pi != nil {
				for _, v := range pi.fields[x.Sel.Name] {
					sts = append(sts, c.expr(v.e, v.s, k))
				}
			}
		}
		return combine(sts)
	case *ast.CompositeLit:
		if k == kTransport && isPkgSel(s, x.Type, pathHTTP, "Transport") {
			return plain
		}
		if k == kOptions {
			if _, ok := x.Type.(*ast.ArrayType); ok {
				var sts []state
				for _, el := range x.Elts {
					sts = append(sts, c.expr(el, s, k))
				}
				if len(sts) == 0 {
					return plain
				}
				return combine(sts)
			}
		}
		return unknown
	case *ast.TypeAssertExpr:
		return c.expr(x.X, s, k)
	case *ast.FuncLit:
		if k == kHandler {
			return plain
		}
		return unknown
	case *ast.CallExpr:
		return c.call(x, s, k)
	}
	return unknown
}

func (c *classifier) call(x *ast.CallExpr, s *scope, k kind) state {
	if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "append" {
		var sts []state
		for _, a := range x.Args {
			sts = append(sts, c.expr(a, s, k))
		}
		return combine(sts)
	}
	if path, name, ok := pkgFunc(s, x.Fun); ok {
		switch {
		case k == kHandler && path == pathHTTP && (name == "HandlerFunc" || name == "NotFoundHandler" ||
			name == "FileServer" || name == "RedirectHandler"):
			return plain
		case k == kOptions && path == pathGRPC:
			// A grpc option constructor that doesn't mention otelgrpc.
			return plain
		}
		if pi := c.pr.infos[path]; pi != nil {
			return c.returns(pi, name, false, k)
		}
		return unknown
	}
	switch f := x.Fun.(type) {
	case *ast.Ident:
		if pi := c.pr.infos[s.pkg.importPath]; pi != nil {
			return c.returns(pi, f.Name, false, k)
		}
	case *ast.SelectorExpr:
		if f.Sel.Name == "Clone" && k == kTransport {
			return c.expr(f.X, s, k)
		}
		// A method call: look for a method with that name in this package.
		if pi := c.pr.infos[s.pkg.importPath]; pi != nil {
			return c.returns(pi, f.Sel.Name, true, k)
		}
	}
	return unknown
}

// returns classifies the first result of every return statement of the
// function (or method) called name.
func (c *classifier) returns(pi *pkgInfo, name string, method bool, k kind) state {
	var sts []state
	for _, fa := range pi.funcs[name] {
		if (fa.d.Recv != nil) != method || fa.d.Body == nil {
			continue
		}
		ast.Inspect(fa.d.Body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) > 0 {
				sts = append(sts, c.expr(r.Results[0], fa.s, k))
			}
			return true
		})
	}
	return combine(sts)
}

// name resolves a local or package-level name.
func (c *classifier) name(name string, s *scope, k kind) state {
	vals := s.assigns[name]
	if len(vals) == 0 {
		if pi := c.pr.infos[s.pkg.importPath]; pi != nil {
			var sts []state
			for _, v := range pi.vars[name] {
				if k == kHandler && isMuxCtor(v.s, v.e) {
					sts = append(sts, c.mux(name, v.s, true))
					continue
				}
				sts = append(sts, c.expr(v.e, v.s, k))
			}
			return combine(sts)
		}
		return unknown
	}
	var sts []state
	for _, v := range vals {
		if k == kHandler && isMuxCtor(s, v) {
			sts = append(sts, c.mux(name, s, false))
			continue
		}
		sts = append(sts, c.expr(v, s, k))
	}
	return combine(sts)
}

func isMuxCtor(s *scope, e ast.Expr) bool {
	return isCallTo(s, e, pathHTTP, "NewServeMux") ||
		isCallTo(s, e, pathChi, "NewRouter", "NewMux") || isCallTo(s, e, pathChiOld, "NewRouter", "NewMux") ||
		isCallTo(s, e, pathGorilla, "NewRouter")
}

var registerMethods = map[string]bool{
	"Handle": true, "HandleFunc": true, "Get": true, "Post": true, "Put": true, "Delete": true,
	"Patch": true, "Head": true, "Options": true, "Method": true, "MethodFunc": true, "Mount": true,
	"Use": true, "With": true, "Route": true, "Group": true, "NewRoute": true, "PathPrefix": true,
	"Path": true, "Handler": true, "HandlerFunc": true, "Connect": true, "Trace": true,
}

// mux decides whether a ServeMux or router named name is instrumented, from
// the calls made on it. It is plain only when every use of it is visible.
func (c *classifier) mux(name string, s *scope, pkgLevel bool) state {
	var bodies []ast.Node
	var scopes []*scope
	if pkgLevel {
		pi := c.pr.infos[s.pkg.importPath]
		for d, sc := range pi.scopes {
			if d.Body != nil {
				bodies = append(bodies, d.Body)
				scopes = append(scopes, sc)
			}
		}
	} else if s.fn != nil && s.fn.Body != nil {
		bodies = append(bodies, s.fn.Body)
		scopes = append(scopes, s)
	}
	regs, wrapped, escaped := 0, 0, false
	for i, b := range bodies {
		sc := scopes[i]
		ast.Inspect(b, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == name && registerMethods[sel.Sel.Name] {
					regs++
					if mentionsInstr(sc, call) {
						wrapped++
					}
					return true
				}
			}
			if mentionsInstr(sc, call.Fun) || isServeCall(sc, call) {
				return true
			}
			for _, a := range call.Args {
				if id, ok := unparen(a).(*ast.Ident); ok && id.Name == name {
					escaped = true
				}
			}
			return true
		})
		// Stored in a struct or returned: other code may register routes.
		ast.Inspect(b, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ReturnStmt:
				for _, r := range n.Results {
					if id, ok := unparen(r).(*ast.Ident); ok && id.Name == name {
						escaped = true
					}
				}
			case *ast.KeyValueExpr:
				if id, ok := unparen(n.Value).(*ast.Ident); ok && id.Name == name {
					if key, ok := n.Key.(*ast.Ident); !ok || key.Name != "Handler" {
						escaped = true
					}
				}
			}
			return true
		})
	}
	switch {
	case wrapped > 0:
		return instr
	case escaped || regs == 0:
		return unknown
	}
	return plain
}

// defaultMux decides about http.DefaultServeMux from http.Handle and
// http.HandleFunc calls anywhere in the program.
func (c *classifier) defaultMux(_ *scope) state {
	regs, wrapped := 0, 0
	c.pr.eachCall(func(s *scope, call *ast.CallExpr, _ []*ast.FuncType) {
		if isPkgSel(s, call.Fun, pathHTTP, "Handle", "HandleFunc") {
			regs++
			if mentionsInstr(s, call) {
				wrapped++
			}
		}
	})
	switch {
	case wrapped > 0:
		return instr
	case regs == 0:
		return unknown
	}
	return plain
}

func isServeCall(s *scope, call *ast.CallExpr) bool {
	return isPkgSel(s, call.Fun, pathHTTP, "ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS")
}

// eachCall visits every call in the program with the function types that
// enclose it, innermost last.
func (pr *prog) eachCall(fn func(s *scope, call *ast.CallExpr, enclosing []*ast.FuncType)) {
	for _, path := range pr.reach {
		pi := pr.infos[path]
		for d, s := range pi.scopes {
			if d.Body == nil || (pr.live != nil && !pr.live[d]) {
				continue
			}
			stack := []*ast.FuncType{d.Type}
			var walk func(n ast.Node)
			walk = func(root ast.Node) {
				ast.Inspect(root, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.FuncLit:
						stack = append(stack, n.Type)
						walk(n.Body)
						stack = stack[:len(stack)-1]
						return false
					case *ast.CallExpr:
						fn(s, n, stack)
					}
					return true
				})
			}
			walk(d.Body)
		}
	}
}

// eachNode visits every node in live function bodies and package vars.
func (pr *prog) eachNode(fn func(s *scope, n ast.Node)) {
	for _, path := range pr.reach {
		pi := pr.infos[path]
		for d, s := range pi.scopes {
			if d.Body != nil && (pr.live == nil || pr.live[d]) {
				ast.Inspect(d.Body, func(n ast.Node) bool { fn(s, n); return true })
			}
		}
		for _, f := range pi.p.files {
			top := &scope{pkg: pi.p, file: f, assigns: map[string][]ast.Expr{}}
			for _, d := range f.ast.Decls {
				if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
					ast.Inspect(g, func(n ast.Node) bool { fn(top, n); return true })
				}
			}
		}
	}
}

// reachable computes which functions the program can run, starting from
// main, init and package-level var initializers. Calls are followed by name:
// local functions, pkg.Func in this tree, and any method with the called
// name. A function named as a value (a handler passed to HandleFunc) counts
// as called. This over-approximates, which only makes tracesplit check more
// code, and it keeps a setup function that main never calls from counting.
func (pr *prog) computeReachable() {
	pr.live = map[*ast.FuncDecl]bool{}
	var queue []*ast.FuncDecl
	mark := func(d *ast.FuncDecl) {
		if d != nil && !pr.live[d] {
			pr.live[d] = true
			queue = append(queue, d)
		}
	}
	byName := func(pi *pkgInfo, name string, method bool) {
		for _, fa := range pi.funcs[name] {
			if (fa.d.Recv != nil) == method {
				mark(fa.d)
			}
		}
	}
	refs := func(s *scope, root ast.Node) {
		ast.Inspect(root, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				byName(pr.infos[s.pkg.importPath], x.Name, false)
			case *ast.SelectorExpr:
				if path, name, ok := pkgFunc(s, x); ok {
					if pi := pr.infos[path]; pi != nil {
						byName(pi, name, false)
					}
					return false
				}
				for _, path := range pr.reach {
					byName(pr.infos[path], x.Sel.Name, true)
				}
			}
			return true
		})
	}
	for _, path := range pr.reach {
		pi := pr.infos[path]
		for _, fa := range pi.funcs["init"] {
			if fa.d.Recv == nil {
				mark(fa.d)
			}
		}
		for _, f := range pi.p.files {
			top := &scope{pkg: pi.p, file: f, assigns: map[string][]ast.Expr{}}
			for _, d := range f.ast.Decls {
				if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
					refs(top, g)
				}
			}
		}
	}
	byName(pr.infos[pr.main.importPath], "main", false)
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		var s *scope
		for _, path := range pr.reach {
			if sc, ok := pr.infos[path].scopes[d]; ok {
				s = sc
				break
			}
		}
		if s != nil && d.Body != nil {
			refs(s, d.Body)
		}
	}
}
