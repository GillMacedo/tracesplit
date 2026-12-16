package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const header = `package main

import (
	"context"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var _ = context.Background
var _ = otelhttp.NewHandler
var _ propagation.TraceContext

func setup() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
}
`

// writeTree writes files under a new temporary directory.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if _, ok := files["go.mod"]; !ok {
		files["go.mod"] = "module example.com/app\n\ngo 1.22\n"
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runJSON(t *testing.T, dir string, extra ...string) (int, report, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(append(append([]string{"-json"}, extra...), dir), &out, &errb)
	var r report
	if code == 0 || code == 1 {
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatalf("bad JSON: %v\n%s", err, out.String())
		}
	}
	return code, r, errb.String()
}

func codes(r report) []string {
	var out []string
	for _, f := range r.Findings {
		out = append(out, f.Code)
	}
	sort.Strings(out)
	return out
}

// check runs main.go = header + body and compares the finding codes.
func check(t *testing.T, body string, want ...string) report {
	t.Helper()
	dir := writeTree(t, map[string]string{"main.go": header + body})
	code, r, stderr := runJSON(t, dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	got := codes(r)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v, want %v", got, want)
		for _, f := range r.Findings {
			t.Logf("%s line %d: %s", f.Code, f.Line, f.Message)
		}
	}
	return r
}

func TestCorrectProgramIsQuiet(t *testing.T) {
	check(t, `
func main() {
	setup()
	client := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), "GET", "http://inventory/stock", nil)
		client.Do(req)
	})
	http.ListenAndServe(":8080", otelhttp.NewHandler(mux, "server"))
}
`)
}

func TestNoPropagator(t *testing.T) {
	dir := writeTree(t, map[string]string{"main.go": `package main

import (
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
}
`})
	code, r, _ := runJSON(t, dir)
	if code != 0 || strings.Join(codes(r), ",") != "NO-PROPAGATOR" {
		t.Fatalf("exit %d, %v", code, codes(r))
	}
	if r.Findings[0].Line != 9 {
		t.Errorf("line %d, want 9", r.Findings[0].Line)
	}
}

func TestSetupNeverCalledDoesNotCount(t *testing.T) {
	// A propagator set in a function main never calls doesn't count.
	dir := writeTree(t, map[string]string{
		"main.go": `package main

import (
	"example.com/app/telemetry"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var _ = telemetry.Setup

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
}
`,
		"telemetry/t.go": `package telemetry

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

func Setup() { otel.SetTextMapPropagator(propagation.TraceContext{}) }

func Unused() { otel.SetTextMapPropagator(propagation.TraceContext{}) }
`})
	// telemetry.Setup is named as a value in a var, so it counts as
	// reachable; Unused does not. Both set the same propagator.
	_, r, _ := runJSON(t, dir)
	if len(r.Findings) != 0 {
		t.Fatalf("got %v", codes(r))
	}
	dir2 := writeTree(t, map[string]string{
		"main.go": `package main

import (
	_ "example.com/app/telemetry"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
}
`,
		"telemetry/t.go": `package telemetry

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

func Setup() { otel.SetTextMapPropagator(propagation.TraceContext{}) }
`})
	_, r, _ = runJSON(t, dir2)
	if strings.Join(codes(r), ",") != "NO-PROPAGATOR" {
		t.Fatalf("got %v", codes(r))
	}
}

func TestPropagatorFromInit(t *testing.T) {
	dir := writeTree(t, map[string]string{"main.go": `package main

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func init() {
	otel.SetTextMapPropagator(propagation.TraceContext{})
}

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
}
`})
	_, r, _ := runJSON(t, dir)
	if len(r.Findings) != 0 {
		t.Fatalf("got %v", codes(r))
	}
}

func TestPropagatorOptions(t *testing.T) {
	cases := []struct {
		name, imports, expr string
		want                string
	}{
		{"baggage only", `"go.opentelemetry.io/otel/propagation"`, `propagation.Baggage{}`, "NO-TRACE-FORMAT"},
		{"empty composite", `"go.opentelemetry.io/otel/propagation"`, `propagation.NewCompositeTextMapPropagator()`, "NO-TRACE-FORMAT"},
		{"b3", `"go.opentelemetry.io/contrib/propagators/b3"`, `b3.New()`, ""},
		{"autoprop", `"go.opentelemetry.io/contrib/propagators/autoprop"`, `autoprop.NewTextMapPropagator()`, ""},
		{"via variable", `"go.opentelemetry.io/otel/propagation"`, `p`, ""},
		{"unknown custom", `"example.com/lib/prop"`, `prop.New()`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := `package main

import (
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	` + c.imports + `
)

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
`
			if c.expr == "p" {
				src += "\tp := propagation.NewCompositeTextMapPropagator(propagation.TraceContext{})\n"
			}
			src += "\totel.SetTextMapPropagator(" + c.expr + ")\n}\n"
			_, r, stderr := runJSON(t, writeTree(t, map[string]string{"main.go": src}))
			if got := strings.Join(codes(r), ","); got != c.want {
				t.Errorf("got %q, want %q %s", got, c.want, stderr)
			}
		})
	}
}

func TestLauncherAndWithPropagatorsAreQuiet(t *testing.T) {
	for name, src := range map[string]string{
		"launcher": `package main

import (
	"github.com/honeycombio/otel-config-go/otelconfig"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func main() {
	otelconfig.ConfigureOpenTelemetry()
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
}
`,
		"with propagators": `package main

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	h := otelhttp.NewHandler(http.NotFoundHandler(), "s", otelhttp.WithPropagators(propagation.TraceContext{}))
	http.ListenAndServe(":1", h)
}
`,
		"not the sdk": `package main

import (
	"go.opentelemetry.io/otel"
	"example.com/vendor/tracer"
)

func main() {
	otel.SetTracerProvider(tracer.NewProvider())
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			_, r, stderr := runJSON(t, writeTree(t, map[string]string{"main.go": src}))
			if len(r.Findings) != 0 {
				t.Errorf("got %v %s", codes(r), stderr)
			}
		})
	}
}

func TestMismatch(t *testing.T) {
	prog := func(imp, expr string) string {
		return `package main

import (
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	` + imp + `
)

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(` + expr + `)
}
`
	}
	tc := prog(`"go.opentelemetry.io/otel/propagation"`, `propagation.TraceContext{}`)
	b3 := prog(`"go.opentelemetry.io/contrib/propagators/b3"`, `b3.New()`)
	both := prog(`"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/contrib/propagators/b3"`, `propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, b3.New())`)

	_, r, _ := runJSON(t, writeTree(t, map[string]string{"cmd/a/main.go": tc, "cmd/b/main.go": tc, "cmd/c/main.go": b3}))
	if strings.Join(codes(r), ",") != "MISMATCH" || !strings.HasSuffix(r.Findings[0].File, filepath.Join("cmd", "c", "main.go")) {
		t.Fatalf("got %+v", r.Findings)
	}
	_, r, _ = runJSON(t, writeTree(t, map[string]string{"cmd/a/main.go": tc, "cmd/c/main.go": both}))
	if len(r.Findings) != 0 {
		t.Fatalf("a program sending both formats must be quiet, got %v", codes(r))
	}
}

func TestClients(t *testing.T) {
	cases := []struct {
		name, body string
		want       []string
	}{
		{"http.Get in handler", `
func main() {
	setup()
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.Get("http://x") })
	http.ListenAndServe(":1", otelhttp.NewHandler(http.DefaultServeMux, "s"))
}`, []string{"PLAIN-CLIENT"}},
		{"http.Get at startup is quiet", `
func main() {
	setup()
	http.Get("http://config")
}`, nil},
		{"http.Get with replaced DefaultTransport", `
func main() {
	setup()
	http.DefaultTransport = otelhttp.NewTransport(http.DefaultTransport)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.Get("http://x") })
}`, []string{"NO-CONTEXT"}},
		{"DefaultClient.Do in handler", `
func handle(w http.ResponseWriter, r *http.Request) {
	req, _ := http.NewRequestWithContext(r.Context(), "GET", "http://x", nil)
	http.DefaultClient.Do(req)
}
func main() { setup(); http.HandleFunc("/", handle) }`, []string{"PLAIN-CLIENT"}},
		{"client literal without transport", `
var c = &http.Client{}
func main() { setup(); _ = c }`, []string{"PLAIN-CLIENT"}},
		{"client with http.Transport", `
func main() { setup(); _ = &http.Client{Transport: &http.Transport{}} }`, []string{"PLAIN-CLIENT"}},
		{"client with cloned default transport", `
func main() { setup(); _ = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()} }`, []string{"PLAIN-CLIENT"}},
		{"client with otel transport via variable", `
func main() {
	setup()
	tr := otelhttp.NewTransport(http.DefaultTransport)
	_ = &http.Client{Transport: tr}
}`, nil},
		{"client with otel transport from helper", `
func transport() http.RoundTripper { return otelhttp.NewTransport(nil) }
func main() { setup(); _ = &http.Client{Transport: transport()} }`, nil},
		{"client with transport set later", `
func main() {
	setup()
	c := &http.Client{}
	c.Transport = otelhttp.NewTransport(http.DefaultTransport)
}`, nil},
		{"client with unknown transport", `
func main(rt http.RoundTripper) { setup(); _ = &http.Client{Transport: rt} }`, nil},
		{"NewRequest in handler", `
func handle(w http.ResponseWriter, r *http.Request) { http.NewRequest("GET", "http://x", nil) }
func main() { setup(); http.HandleFunc("/", handle) }`, []string{"NO-CONTEXT"}},
		{"NewRequest with WithContext later", `
func handle(w http.ResponseWriter, r *http.Request) {
	req, _ := http.NewRequest("GET", "http://x", nil)
	req = req.WithContext(r.Context())
}
func main() { setup(); http.HandleFunc("/", handle) }`, nil},
		{"NewRequest in a function with ctx", `
func call(ctx context.Context) { http.NewRequest("GET", "http://x", nil) }
func main() { setup(); call(context.Background()) }`, []string{"NO-CONTEXT"}},
		{"NewRequest without a context in scope", `
func call() { http.NewRequest("GET", "http://x", nil) }
func main() { setup(); call() }`, nil},
		{"Background with ctx available", `
func call(ctx context.Context) { http.NewRequestWithContext(context.Background(), "GET", "http://x", nil) }
func main() { setup(); call(context.Background()) }`, []string{"NO-CONTEXT"}},
		{"blank ctx parameter", `
func call(_ context.Context) { http.NewRequest("GET", "http://x", nil) }
func main() { setup(); call(nil) }`, nil},
		{"dead code is not checked", `
func unused(w http.ResponseWriter, r *http.Request) { http.Get("http://x") }
func main() { setup() }`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { check(t, c.body, c.want...) })
	}
}

func TestServers(t *testing.T) {
	cases := []struct {
		name, body string
		want       []string
	}{
		{"plain mux", `
func main() {
	setup()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	http.ListenAndServe(":1", mux)
}`, []string{"PLAIN-SERVER"}},
		{"wrapped mux", `
func main() {
	setup()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	http.ListenAndServe(":1", otelhttp.NewHandler(mux, "s"))
}`, nil},
		{"wrapped through variable in Server", `
func main() {
	setup()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	h := otelhttp.NewHandler(mux, "s")
	srv := &http.Server{Handler: h}
	srv.ListenAndServe()
}`, nil},
		{"Server with plain mux", `
func main() {
	setup()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	srv := &http.Server{Addr: ":1", Handler: mux}
	srv.ListenAndServe()
}`, []string{"PLAIN-SERVER"}},
		{"default mux with plain routes", `
func main() {
	setup()
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	http.ListenAndServe(":1", nil)
}`, []string{"PLAIN-SERVER"}},
		{"middleware tracesplit can't see into", `
func logging(h http.Handler) http.Handler { return h }
func main() {
	setup()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {})
	http.ListenAndServe(":1", logging(mux))
}`, nil},
		{"mux passed to another function", `
func routes(m *http.ServeMux) {}
func main() {
	setup()
	mux := http.NewServeMux()
	routes(mux)
	http.ListenAndServe(":1", mux)
}`, nil},
		{"some routes wrapped", `
func main() {
	setup()
	mux := http.NewServeMux()
	mux.Handle("/a", otelhttp.NewHandler(http.NotFoundHandler(), "a"))
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) {})
	http.ListenAndServe(":1", mux)
}`, []string{"PLAIN-ROUTE"}},
		{"bare handler func", `
func main() {
	setup()
	http.ListenAndServe(":1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
}`, []string{"PLAIN-SERVER"}},
		{"manual extraction", `
func main() {
	setup()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	})
	http.ListenAndServe(":1", mux)
}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { check(t, c.body, c.want...) })
	}
}

func TestRouters(t *testing.T) {
	src := func(use string) string {
		return `package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/riandyrn/otelchi"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var _ = otelchi.Middleware

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
	r := chi.NewRouter()
	` + use + `
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {})
	http.ListenAndServe(":1", r)
}
`
	}
	_, r, _ := runJSON(t, writeTree(t, map[string]string{"main.go": src(`r.Use(otelchi.Middleware("s"))`)}))
	if len(r.Findings) != 0 {
		t.Errorf("router with otelchi: %v", codes(r))
	}
	_, r, _ = runJSON(t, writeTree(t, map[string]string{"main.go": src(``)}))
	if strings.Join(codes(r), ",") != "PLAIN-SERVER" {
		t.Errorf("router without middleware: %v", codes(r))
	}
}

func TestGRPC(t *testing.T) {
	prog := func(body string) string {
		return `package main

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var _ = otelgrpc.NewClientHandler
var _ = insecure.NewCredentials

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
` + body + `
}
`
	}
	cases := []struct {
		name, body string
		want       string
	}{
		{"plain server", `grpc.NewServer()`, "PLAIN-GRPC-SERVER"},
		{"server with handler", `grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))`, ""},
		{"server with opts slice", `opts := []grpc.ServerOption{grpc.MaxRecvMsgSize(1)}
	opts = append(opts, grpc.StatsHandler(otelgrpc.NewServerHandler()))
	grpc.NewServer(opts...)`, ""},
		{"server with plain opts slice", `opts := []grpc.ServerOption{grpc.MaxRecvMsgSize(1)}
	grpc.NewServer(opts...)`, "PLAIN-GRPC-SERVER"},
		{"server with unknown opts", `grpc.NewServer(serverOpts()...)`, ""},
		{"plain client", `grpc.NewClient("x", grpc.WithTransportCredentials(insecure.NewCredentials()))`, "PLAIN-GRPC-CLIENT"},
		{"client with handler", `grpc.NewClient("x", grpc.WithStatsHandler(otelgrpc.NewClientHandler()))`, ""},
		{"DialContext plain", `grpc.DialContext(nil, "x")`, "PLAIN-GRPC-CLIENT"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, r, stderr := runJSON(t, writeTree(t, map[string]string{"main.go": prog(c.body)}))
			if got := strings.Join(codes(r), ","); got != c.want {
				t.Errorf("got %q, want %q %s", got, c.want, stderr)
			}
		})
	}
}

func TestSharedPackageReportedOnce(t *testing.T) {
	lib := `package client

import "net/http"

var Plain = &http.Client{}
`
	prog := header + `
import _ "example.com/app/client"
`
	_ = prog
	main := `package main

import (
	"example.com/app/client"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func main() {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
	_ = client.Plain
}
`
	_, r, _ := runJSON(t, writeTree(t, map[string]string{"client/c.go": lib, "cmd/a/main.go": main, "cmd/b/main.go": main}))
	if len(r.Findings) != 1 || len(r.Findings[0].Programs) != 2 {
		t.Fatalf("got %+v", r.Findings)
	}
}

func TestBuildTimeInstrumentationIsSkipped(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"go.mod":  "module example.com/app\n\ngo 1.24\n\ntool go.opentelemetry.io/otelc/tool/cmd/otelc\n",
		"main.go": header + "\nfunc main() { _ = &http.Client{} }\n",
	})
	code, _, stderr := runJSON(t, dir, "-fail")
	if code != exitUntrusted || !strings.Contains(stderr, "instrumented at build time") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

func TestBuildConstraints(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.go":    header + "\nfunc main() { setup() }\n",
		"windows.go": "//go:build windows\n\npackage main\n\nimport \"net/http\"\n\nvar c = &http.Client{}\n",
	})
	_, r, _ := runJSON(t, dir)
	if len(r.Findings) != 0 {
		t.Fatalf("linux build: %v", codes(r))
	}
	_, r, _ = runJSON(t, dir, "-goos", "windows")
	if strings.Join(codes(r), ",") != "PLAIN-CLIENT" {
		t.Fatalf("windows build: %v", codes(r))
	}
}

func TestFailFlag(t *testing.T) {
	bad := writeTree(t, map[string]string{"main.go": header + "\nfunc main() { setup(); _ = &http.Client{} }\n"})
	good := writeTree(t, map[string]string{"main.go": header + "\nfunc main() { setup() }\n"})
	var out, errb bytes.Buffer
	if c := run([]string{bad}, &out, &errb); c != 0 {
		t.Errorf("findings without -fail: exit %d", c)
	}
	if c := run([]string{"-fail", bad}, &out, &errb); c != 1 {
		t.Errorf("findings with -fail: exit %d", c)
	}
	if c := run([]string{"-fail", good}, &out, &errb); c != 0 {
		t.Errorf("clean with -fail: exit %d", c)
	}
}

func TestUntrustedInput(t *testing.T) {
	good := header + "\nfunc main() { setup() }\n"
	cases := map[string]map[string]string{
		"empty go file":            {"main.go": good, "util.go": ""},
		"garbage go file":          {"main.go": good, "util.go": "\x00\x01\x02 not go at all"},
		"cut go file":              {"main.go": good[:len(good)-20]},
		"conflict markers":         {"main.go": good + "<<<<<<< HEAD\nvar a = 1\n=======\nvar a = 2\n>>>>>>> branch\n"},
		"failed build output":      {"main.go": "# example.com/app\n./main.go:3:2: undefined: foo\n"},
		"empty go.mod":             {"go.mod": "", "main.go": good},
		"garbage go.mod":           {"go.mod": "this is not a go.mod\n", "main.go": good},
		"cut go.mod":               {"go.mod": "module example.com/app\n\ngo 1.22\n\nrequire (\n\tgo.opentelemetry.io/otel v1.0.0\n", "main.go": good},
		"go.mod with error output": {"go.mod": "module example.com/app\ngo: errors parsing go.mod:\n", "main.go": good},
		"mixed packages":           {"main.go": good, "other.go": "package other\n"},
		"no go files":              {"README": "hi"},
		"no main package":          {"lib.go": "package lib\n"},
		"no OpenTelemetry":         {"main.go": "package main\n\nfunc main() {}\n"},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, files)
			for _, args := range [][]string{{dir}, {"-fail", dir}, {"-json", dir}} {
				var out, errb bytes.Buffer
				code := run(args, &out, &errb)
				if code != exitUntrusted {
					t.Errorf("%v: exit %d, want 3\n%s%s", args, code, out.String(), errb.String())
				}
				if out.Len() != 0 {
					t.Errorf("%v: printed a result: %s", args, out.String())
				}
			}
		})
	}
	t.Run("no go.mod", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "main.go"), []byte(good), 0o644)
		if code := run([]string{dir}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitUntrusted {
			t.Errorf("exit %d", code)
		}
	})
	t.Run("a file, not a directory", func(t *testing.T) {
		dir := writeTree(t, map[string]string{"main.go": good})
		if code := run([]string{filepath.Join(dir, "main.go")}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitUntrusted {
			t.Errorf("exit %d", code)
		}
	})
	t.Run("missing directory", func(t *testing.T) {
		if code := run([]string{filepath.Join(t.TempDir(), "nope")}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitUntrusted {
			t.Errorf("exit %d", code)
		}
	})
}

func TestUsage(t *testing.T) {
	if code := run([]string{"-nope"}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitUsage {
		t.Errorf("exit %d", code)
	}
}

func TestImportName(t *testing.T) {
	for path, want := range map[string]string{
		"github.com/go-chi/chi/v5":           "chi",
		"go.opentelemetry.io/otel/sdk/trace": "trace",
		"gopkg.in/yaml.v3":                   "yaml",
		"github.com/go-logr/logr":            "logr",
		"net/http":                           "http",
	} {
		if got := importName(path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}

func TestSubdirectoryReadsWholeModule(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"cmd/api/main.go": `package main

import "example.com/app/telemetry"

func main() { telemetry.Setup() }
`,
		"cmd/other/main.go": header + "\nfunc main() { setup(); _ = &http.Client{} }\n",
		"telemetry/t.go": `package telemetry

import (
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func Setup() { otel.SetTracerProvider(sdktrace.NewTracerProvider()) }
`})
	code, r, stderr := runJSON(t, filepath.Join(dir, "cmd", "api"))
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if strings.Join(codes(r), ",") != "NO-PROPAGATOR" || len(r.Programs) != 1 {
		t.Fatalf("got %v, programs %+v", codes(r), r.Programs)
	}
}

func TestMissingInModulePackage(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.go": `package main

import (
	"example.com/app/gen"
	"go.opentelemetry.io/otel"
)

var _ = otel.Tracer
var _ = gen.X

func main() {}
`,
		"gen/only_windows.go": "//go:build windows\n\npackage gen\n\nvar X = 1\n",
	})
	for _, args := range [][]string{{dir}, {"-fail", dir}} {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != exitUntrusted || out.Len() != 0 {
			t.Errorf("%v: exit %d, out %q", args, code, out.String())
		}
	}
	var out, errb bytes.Buffer
	if code := run([]string{"-goos", "windows", dir}, &out, &errb); code != 0 {
		t.Errorf("windows: exit %d %s", code, errb.String())
	}
}
