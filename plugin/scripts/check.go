package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"
)

type finding struct {
	Code     string   `json:"code"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Programs []string `json:"programs"`
	Message  string   `json:"message"`
}

// progSummary is what tracesplit learned about one program's setup.
type progSummary struct {
	Program    string   `json:"program"`
	Dir        string   `json:"dir"`
	Traced     bool     `json:"traced"`
	Skipped    bool     `json:"skipped"`
	Setup      string   `json:"setup"`
	Propagator []string `json:"propagator,omitempty"`
}

type report struct {
	Modules  int           `json:"modules"`
	Packages int           `json:"packages"`
	Files    int           `json:"files"`
	Programs []progSummary `json:"programs"`
	Findings []finding     `json:"findings"`
}

type propSet struct {
	formats map[string]bool
	unknown bool
	pos     token.Pos
	s       *scope
}

func analyze(t *tree) *report {
	infos := map[string]*pkgInfo{}
	for path, p := range t.pkgs {
		infos[path] = indexPkg(p)
	}
	r := &report{Modules: len(t.modules), Packages: len(t.pkgs), Files: t.nfiles}
	byKey := map[string]*finding{}
	add := func(code string, pos token.Pos, program, msg string) {
		position := t.fset.Position(pos)
		key := fmt.Sprintf("%s|%s|%d|%s", code, position.Filename, position.Line, msg)
		if f, ok := byKey[key]; ok {
			for _, p := range f.Programs {
				if p == program {
					return
				}
			}
			f.Programs = append(f.Programs, program)
			return
		}
		byKey[key] = &finding{Code: code, File: position.Filename, Line: position.Line, Programs: []string{program}, Message: msg}
	}

	var mains []*pkg
	for _, p := range t.pkgs {
		if p.name == "main" && t.wanted(p.dir) {
			mains = append(mains, p)
		}
	}
	sort.Slice(mains, func(i, j int) bool { return mains[i].importPath < mains[j].importPath })

	type progProp struct {
		name string
		ps   *propSet
	}
	var props []progProp
	for _, m := range mains {
		pr := &prog{main: m, reach: t.reach(m), infos: infos, t: t}
		sum := progSummary{Program: m.importPath, Dir: m.dir}
		if m.buildIn != "" {
			sum.Skipped = true
			sum.Setup = "built with " + m.buildIn + ", which adds instrumentation at build time, not checked"
			r.Programs = append(r.Programs, sum)
			continue
		}
		if !pr.traced() {
			sum.Setup = "no OpenTelemetry import, not checked"
			r.Programs = append(r.Programs, sum)
			continue
		}
		sum.Traced = true
		pr.computeReachable()
		pr.prepare()
		ps := pr.checkSetup(&sum, func(code string, pos token.Pos, msg string) { add(code, pos, m.importPath, msg) })
		if ps != nil && !ps.unknown && len(ps.formats) > 0 {
			props = append(props, progProp{m.importPath, ps})
		}
		pr.checkClients(func(code string, pos token.Pos, msg string) { add(code, pos, m.importPath, msg) })
		pr.checkServers(func(code string, pos token.Pos, msg string) { add(code, pos, m.importPath, msg) })
		r.Programs = append(r.Programs, sum)
	}

	// Programs in one tree usually talk to each other. One that shares no
	// trace format with any other can't continue their traces.
	for i, p := range props {
		mine := traceOnly(p.ps.formats)
		if len(mine) == 0 {
			continue
		}
		var others []string
		shared := false
		for j, q := range props {
			theirs := traceOnly(q.ps.formats)
			if i == j || len(theirs) == 0 {
				continue
			}
			if intersects(mine, theirs) {
				shared = true
				break
			}
			others = append(others, fmt.Sprintf("%s (%s)", q.name, strings.Join(sortedKeys(theirs), ", ")))
		}
		if shared || len(others) == 0 {
			continue
		}
		add("MISMATCH", p.ps.pos, p.name, fmt.Sprintf(
			"This program propagates traces only as %s, and the other programs here use other formats: %s. When they call each other the callee finds no trace header it reads and starts a new trace. Fix: use the same format everywhere, or add propagation.TraceContext{} to this composite propagator so both are sent and read.",
			strings.Join(sortedKeys(mine), " and "), strings.Join(others, "; ")))
	}

	for _, f := range byKey {
		sort.Strings(f.Programs)
		r.Findings = append(r.Findings, *f)
	}
	sort.Slice(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Code < b.Code
	})
	return r
}

func traceOnly(m map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		if traceFormats[k] {
			out[k] = true
		}
	}
	return out
}

func intersects(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (pr *prog) traced() bool {
	for _, path := range pr.reach {
		for _, f := range pr.infos[path].p.files {
			for _, ip := range f.imports {
				if usesOtel(ip) {
					return true
				}
			}
		}
	}
	return false
}

func (pr *prog) importsAny(pred func(string) bool) (string, bool) {
	for _, path := range pr.reach {
		for _, f := range pr.infos[path].p.files {
			for _, ip := range f.imports {
				if pred(ip) {
					return ip, true
				}
			}
		}
	}
	return "", false
}

// prepare finds program-wide facts: replaced default transports and
// handwritten header extraction.
func (pr *prog) prepare() {
	pr.defaultTransport, pr.defaultClient = plain, plain
	// DefaultTransport first, since a client without a Transport uses it.
	var sts []state
	pr.eachNode(func(s *scope, n ast.Node) {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return
		}
		for i, l := range as.Lhs {
			if isPkgSel(s, l, pathHTTP, "DefaultTransport") {
				sts = append(sts, pr.classify(as.Rhs[i], s, kTransport))
			}
		}
	})
	if len(sts) > 0 {
		pr.defaultTransport = combine(sts)
	}
	pr.defaultClient = pr.defaultTransport
	var cs []state
	pr.eachNode(func(s *scope, n ast.Node) {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return
		}
		for i, l := range as.Lhs {
			if isPkgSel(s, l, pathHTTP, "DefaultClient") {
				cs = append(cs, pr.clientLit(as.Rhs[i], s))
			}
			if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == "Transport" && isPkgSel(s, sel.X, pathHTTP, "DefaultClient") {
				cs = append(cs, pr.classify(as.Rhs[i], s, kTransport))
			}
		}
	})
	if len(cs) > 0 {
		pr.defaultClient = combine(cs)
	}
	pr.eachCall(func(s *scope, call *ast.CallExpr, _ []*ast.FuncType) {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Extract" {
			for _, a := range call.Args {
				if isCallTo(s, a, pathPropagation, "HeaderCarrier") {
					pr.manualExtract = true
				}
				if cl, ok := unparen(a).(*ast.CallExpr); ok {
					if p, _, ok := pkgFunc(s, cl.Fun); ok && p == pathPropagation {
						pr.manualExtract = true
					}
				}
			}
		}
	})
}

// clientLit classifies an expression that should be an *http.Client.
func (pr *prog) clientLit(e ast.Expr, s *scope) state {
	if lit, ok := unparen(e).(*ast.CompositeLit); ok && isPkgSel(s, lit.Type, pathHTTP, "Client") {
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Transport" {
					return pr.classify(kv.Value, s, kTransport)
				}
			}
		}
		return pr.defaultTransport
	}
	if mentionsInstr(s, e) {
		return instr
	}
	return unknown
}

// checkSetup finds where the program installs a tracer provider and a
// propagator.
func (pr *prog) checkSetup(sum *progSummary, add func(string, token.Pos, string)) *propSet {
	var setTP []token.Pos
	var tpScope []*scope
	sdk := false
	var props []*propSet
	withProp := false
	pr.eachCall(func(s *scope, call *ast.CallExpr, _ []*ast.FuncType) {
		switch {
		case isPkgSel(s, call.Fun, pathOtel, "SetTracerProvider"):
			setTP = append(setTP, call.Pos())
			tpScope = append(tpScope, s)
		case isPkgSel(s, call.Fun, pathSDKTrace, "NewTracerProvider"):
			sdk = true
		case isPkgSel(s, call.Fun, pathOtel, "SetTextMapPropagator") && len(call.Args) == 1:
			ps := &propSet{formats: map[string]bool{}, pos: call.Pos(), s: s}
			pr.formats(call.Args[0], s, ps, 0)
			props = append(props, ps)
		}
		if p, n, ok := pkgFunc(s, call.Fun); ok && n == "WithPropagators" && instrumentation(p) {
			withProp = true
		}
	})
	if l, ok := pr.importsAny(launcher); ok {
		sum.Setup = "set up by " + l
		return nil
	}
	if len(setTP) == 0 {
		sum.Setup = "no otel.SetTracerProvider call found in the program's packages in this tree"
		if len(props) > 0 {
			ps := props[0]
			sum.Propagator = describe(ps)
		}
		return nil
	}
	pos := pr.t.fset.Position(setTP[0])
	sum.Setup = fmt.Sprintf("otel.SetTracerProvider at %s:%d", pos.Filename, pos.Line)
	if !sdk {
		sum.Setup += " (not the OpenTelemetry SDK's provider, propagator not checked)"
		return nil
	}
	if len(props) == 0 {
		if withProp {
			sum.Propagator = []string{"set per handler or transport with WithPropagators"}
			return nil
		}
		sum.Propagator = []string{"none (the global default does nothing)"}
		add("NO-PROPAGATOR", setTP[0], "The program installs an OpenTelemetry SDK tracer provider but never calls otel.SetTextMapPropagator, and the global propagator does nothing until it is set. otelhttp and otelgrpc then neither read nor write trace headers: each request this program serves starts a new trace, and the services it calls start their own. Fix: next to otel.SetTracerProvider, call otel.SetTextMapPropagator with propagation.NewCompositeTextMapPropagator( propagation.TraceContext{}, propagation.Baggage{}).")
		return nil
	}
	ps := props[len(props)-1]
	sum.Propagator = describe(ps)
	if !ps.unknown && len(traceOnly(ps.formats)) == 0 {
		add("NO-TRACE-FORMAT", ps.pos, fmt.Sprintf("The global propagator only carries %s, which holds no trace ID. otelhttp and otelgrpc send and read no trace context, so every service starts a new trace. Fix: add propagation.TraceContext{} to the composite propagator.", strings.Join(sortedKeys(ps.formats), " and ")))
	}
	return ps
}

func describe(ps *propSet) []string {
	out := sortedKeys(ps.formats)
	if ps.unknown {
		out = append(out, "(and something tracesplit can't follow)")
	}
	return out
}

// formats collects the propagation formats an expression builds.
func (pr *prog) formats(e ast.Expr, s *scope, ps *propSet, depth int) {
	if depth > 5 {
		ps.unknown = true
		return
	}
	e = unparen(e)
	switch x := e.(type) {
	case *ast.CompositeLit:
		switch {
		case isPkgSel(s, x.Type, pathPropagation, "TraceContext"):
			ps.formats["tracecontext"] = true
		case isPkgSel(s, x.Type, pathPropagation, "Baggage"):
			ps.formats["baggage"] = true
		case isPkgSel(s, x.Type, pathJaegerProp, "Jaeger"):
			ps.formats["jaeger"] = true
		case isPkgSel(s, x.Type, pathOTProp, "OT"):
			ps.formats["ottrace"] = true
		case isPkgSel(s, x.Type, pathXRayProp, "Propagator"):
			ps.formats["xray"] = true
		default:
			ps.unknown = true
		}
	case *ast.CallExpr:
		switch {
		case isPkgSel(s, x.Fun, pathPropagation, "NewCompositeTextMapPropagator"):
			for _, a := range x.Args {
				pr.formats(a, s, ps, depth+1)
			}
		case isPkgSel(s, x.Fun, pathB3, "New"):
			ps.formats["b3"] = true
		case isPkgSel(s, x.Fun, pathAutoprop, "NewTextMapPropagator"):
			if len(x.Args) == 0 {
				// OTEL_PROPAGATORS, which defaults to tracecontext,baggage.
				ps.formats["tracecontext"] = true
				ps.formats["baggage"] = true
				ps.formats["OTEL_PROPAGATORS"] = true
			}
			for _, a := range x.Args {
				pr.formats(a, s, ps, depth+1)
			}
		case isPkgSel(s, x.Fun, pathOtel, "GetTextMapPropagator"):
			ps.unknown = true
		default:
			if id, ok := x.Fun.(*ast.Ident); ok {
				pi := pr.infos[s.pkg.importPath]
				found := false
				for _, fa := range pi.funcs[id.Name] {
					if fa.d.Recv != nil || fa.d.Body == nil {
						continue
					}
					ast.Inspect(fa.d.Body, func(n ast.Node) bool {
						if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) > 0 {
							found = true
							pr.formats(r.Results[0], fa.s, ps, depth+1)
						}
						return true
					})
				}
				if !found {
					ps.unknown = true
				}
				return
			}
			ps.unknown = true
		}
	case *ast.Ident:
		vals := s.assigns[x.Name]
		if len(vals) == 0 {
			vals = nil
			for _, v := range pr.infos[s.pkg.importPath].vars[x.Name] {
				pr.formats(v.e, v.s, ps, depth+1)
			}
			if len(pr.infos[s.pkg.importPath].vars[x.Name]) == 0 {
				ps.unknown = true
			}
			return
		}
		for _, v := range vals {
			pr.formats(v, s, ps, depth+1)
		}
	default:
		ps.unknown = true
	}
}

var defaultClientFuncs = []string{"Get", "Head", "Post", "PostForm"}

// checkClients reports outgoing HTTP and gRPC calls that send no trace
// context.
func (pr *prog) checkClients(add func(string, token.Pos, string)) {
	pr.eachCall(func(s *scope, call *ast.CallExpr, enc []*ast.FuncType) {
		ctxAvail := false
		for _, ft := range enc {
			if hasTraceParam(s, ft) {
				ctxAvail = true
			}
		}
		switch {
		case isPkgSel(s, call.Fun, pathHTTP, defaultClientFuncs...) || isDefaultClientMethod(s, call, defaultClientFuncs...):
			if !ctxAvail {
				return
			}
			name := calleeName(call)
			if pr.defaultClient == plain {
				add("PLAIN-CLIENT", call.Pos(), fmt.Sprintf("%s uses http.DefaultClient, whose transport has no OpenTelemetry instrumentation, and it takes no context. The request carries no traceparent header and gets no client span, so the service it calls starts a new trace. Fix: build the request with http.NewRequestWithContext(ctx, ...) and send it with a client whose Transport is otelhttp.NewTransport(http.DefaultTransport).", name))
			} else {
				add("NO-CONTEXT", call.Pos(), fmt.Sprintf("%s takes no context, so the request runs under context.Background() even though this function has the caller's context. Its client span and the traceparent header it sends start a new trace instead of continuing the caller's. Fix: http.NewRequestWithContext(ctx, ...) and client.Do(req).", name))
			}
		case isDefaultClientMethod(s, call, "Do"):
			if ctxAvail && pr.defaultClient == plain {
				add("PLAIN-CLIENT", call.Pos(), "http.DefaultClient has no OpenTelemetry instrumentation in this program, so this request carries no traceparent header and gets no client span. The service it calls starts a new trace. Fix: send it with a client whose Transport is otelhttp.NewTransport(http.DefaultTransport).")
			}
		case isPkgSel(s, call.Fun, pathHTTP, "NewRequest"):
			if ctxAvail && !rewrapped(s, call) {
				add("NO-CONTEXT", call.Pos(), "http.NewRequest gives the request context.Background(), although this function has the caller's context. otelhttp starts the client span from the request's context, so the span and the traceparent header it sends begin a new trace. Fix: http.NewRequestWithContext(ctx, ...), with the context of the incoming request.")
			}
		case isPkgSel(s, call.Fun, pathHTTP, "NewRequestWithContext") && len(call.Args) > 0:
			if ctxAvail && isCallTo(s, call.Args[0], pathContext, "Background", "TODO") {
				add("NO-CONTEXT", call.Pos(), fmt.Sprintf("The request is built with %s although this function has the caller's context, so its client span and the traceparent header it sends begin a new trace. Fix: pass the incoming context (ctx, or r.Context() in a handler).", exprString(call.Args[0])))
			}
		case isPkgSel(s, call.Fun, pathGRPC, "NewClient", "Dial", "DialContext"):
			opts := call.Args
			if len(opts) > 0 {
				opts = opts[1:] // target
			}
			if isPkgSel(s, call.Fun, pathGRPC, "DialContext") && len(opts) > 0 {
				opts = opts[1:]
			}
			if pr.optsState(opts, s) == plain {
				add("PLAIN-GRPC-CLIENT", call.Pos(), fmt.Sprintf("%s has no otelgrpc stats handler or interceptor among its options, so calls on this connection send no trace context and the server starts a new trace. Fix: add grpc.WithStatsHandler(otelgrpc.NewClientHandler()).", calleeName(call)))
			}
		case isPkgSel(s, call.Fun, pathGRPC, "NewServer"):
			if pr.optsState(call.Args, s) == plain && !pr.manualExtract {
				add("PLAIN-GRPC-SERVER", call.Pos(), "grpc.NewServer has no otelgrpc stats handler or interceptor among its options, so it never reads the trace context callers send. Spans started in its methods begin new traces. Fix: add grpc.StatsHandler(otelgrpc.NewServerHandler()).")
			}
		}
	})
	pr.eachNode(func(s *scope, n ast.Node) {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || !isPkgSel(s, lit.Type, pathHTTP, "Client") {
			return
		}
		st := pr.clientLit(lit, s)
		if st == plain && !laterTransport(s, lit, pr) {
			add("PLAIN-CLIENT", lit.Pos(), "This http.Client's transport has no OpenTelemetry instrumentation, so requests sent with it carry no traceparent header and get no client span. Any service it calls starts a new trace. Fix: set Transport: otelhttp.NewTransport(base), where base is the transport used now (http.DefaultTransport if none is set).")
		}
	})
}

// laterTransport reports whether the client literal is assigned to a name
// whose Transport field is set afterwards in the same function.
func laterTransport(s *scope, lit *ast.CompositeLit, pr *prog) bool {
	if s.fn == nil {
		return false
	}
	for key, vals := range s.assigns {
		for _, v := range vals {
			if unparen(v) == lit {
				if ts, ok := s.assigns[key+".Transport"]; ok {
					var sts []state
					for _, e := range ts {
						sts = append(sts, pr.classify(e, s, kTransport))
					}
					return combine(sts) != plain
				}
			}
		}
	}
	return false
}

func (pr *prog) optsState(args []ast.Expr, s *scope) state {
	var sts []state
	for _, a := range args {
		sts = append(sts, pr.classify(a, s, kOptions))
	}
	if len(sts) == 0 {
		return plain
	}
	// Every option must be known to be plain for the call to be plain.
	all := plain
	for _, st := range sts {
		if st == instr {
			return instr
		}
		if st == unknown {
			all = unknown
		}
	}
	return all
}

func isDefaultClientMethod(s *scope, call *ast.CallExpr, names ...string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !isPkgSel(s, sel.X, pathHTTP, "DefaultClient") {
		return false
	}
	for _, n := range names {
		if sel.Sel.Name == n {
			return true
		}
	}
	return false
}

// rewrapped reports whether a request from http.NewRequest gets a context
// later with WithContext or Clone.
func rewrapped(s *scope, call *ast.CallExpr) bool {
	if s.fn == nil || s.fn.Body == nil {
		return false
	}
	var names []string
	for key, vals := range s.assigns {
		for _, v := range vals {
			if v == ast.Expr(call) {
				names = append(names, key)
			}
		}
	}
	found := false
	ast.Inspect(s.fn.Body, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "WithContext" || sel.Sel.Name == "Clone") {
			for _, nm := range names {
				if exprKey(sel.X) == nm {
					found = true
				}
			}
		}
		return true
	})
	return found
}

func calleeName(call *ast.CallExpr) string {
	return exprString(call.Fun)
}

func exprString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprString(x.X) + "." + x.Sel.Name
	case *ast.CallExpr:
		return exprString(x.Fun) + "()"
	}
	return "..."
}

// checkServers reports HTTP servers whose handler doesn't read the trace
// context of incoming requests.
func (pr *prog) checkServers(add func(string, token.Pos, string)) {
	if pr.manualExtract {
		return
	}
	report := func(s *scope, pos token.Pos, h ast.Expr, what string) {
		var st state
		if h == nil {
			st = (&classifier{pr: pr, visited: map[ast.Expr]bool{}}).defaultMux(s)
		} else {
			st = pr.classify(h, s, kHandler)
		}
		if st != plain {
			return
		}
		add("PLAIN-SERVER", pos, fmt.Sprintf("%s serves a handler with no OpenTelemetry middleware, so incoming traceparent headers are never read. Spans started in its handlers, and calls they make, begin new traces. Fix: wrap the handler with otelhttp.NewHandler(handler, \"server\"), or use the otel middleware of your router.", what))
	}
	pr.eachCall(func(s *scope, call *ast.CallExpr, _ []*ast.FuncType) {
		switch {
		case isPkgSel(s, call.Fun, pathHTTP, "ListenAndServe", "Serve") && len(call.Args) == 2:
			report(s, call.Pos(), call.Args[1], calleeName(call))
		case isPkgSel(s, call.Fun, pathHTTP, "ListenAndServeTLS") && len(call.Args) == 4:
			report(s, call.Pos(), call.Args[3], calleeName(call))
		case isPkgSel(s, call.Fun, pathHTTP, "ServeTLS") && len(call.Args) == 4:
			report(s, call.Pos(), call.Args[1], calleeName(call))
		}
	})
	pr.eachNode(func(s *scope, n ast.Node) {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || !isPkgSel(s, lit.Type, pathHTTP, "Server") {
			return
		}
		var h ast.Expr
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Handler" {
					h = kv.Value
				}
			}
		}
		if h == nil && laterHandler(s, lit) {
			return
		}
		report(s, lit.Pos(), h, "This http.Server")
	})
	pr.checkRoutes(add)
}

func laterHandler(s *scope, lit *ast.CompositeLit) bool {
	for key, vals := range s.assigns {
		for _, v := range vals {
			if unparen(v) == lit {
				if _, ok := s.assigns[key+".Handler"]; ok {
					return true
				}
			}
		}
	}
	return false
}

// checkRoutes reports routes left out when a program wraps some routes of
// a ServeMux with otelhttp and not others.
func (pr *prog) checkRoutes(add func(string, token.Pos, string)) {
	type reg struct {
		s    *scope
		call *ast.CallExpr
	}
	byMux := map[string][]reg{}
	pr.eachCall(func(s *scope, call *ast.CallExpr, _ []*ast.FuncType) {
		if len(call.Args) != 2 {
			return
		}
		if isPkgSel(s, call.Fun, pathHTTP, "Handle", "HandleFunc") {
			byMux["http.DefaultServeMux"] = append(byMux["http.DefaultServeMux"], reg{s, call})
			return
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
			return
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return
		}
		var ctor []ast.Expr
		ctor = append(ctor, s.assigns[id.Name]...)
		for _, v := range pr.infos[s.pkg.importPath].vars[id.Name] {
			ctor = append(ctor, v.e)
		}
		for _, c := range ctor {
			if isCallTo(s, c, pathHTTP, "NewServeMux") {
				key := s.pkg.importPath + "." + id.Name
				if s.fn != nil {
					key += "@" + s.fn.Name.Name
				}
				byMux[key] = append(byMux[key], reg{s, call})
				return
			}
		}
	})
	for _, regs := range byMux {
		wrapped := 0
		for _, r := range regs {
			if mentionsInstr(r.s, r.call) {
				wrapped++
			}
		}
		if wrapped == 0 || wrapped == len(regs) {
			continue
		}
		for _, r := range regs {
			if mentionsInstr(r.s, r.call) {
				continue
			}
			add("PLAIN-ROUTE", r.call.Pos(), fmt.Sprintf("Other routes on this ServeMux are wrapped with otelhttp, but %s is not. Requests to it don't read the caller's trace context, so its spans and calls begin new traces. Fix: wrap this handler with otelhttp.NewHandler too, or wrap the whole mux once.", routeName(r.call)))
		}
	}
}

func routeName(call *ast.CallExpr) string {
	if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
		return "the route " + lit.Value
	}
	return "this route"
}
