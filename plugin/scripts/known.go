package main

import "strings"

// Import paths tracesplit knows. Each entry was checked against the
// package's source at the version named in docs/sources.md.
const (
	pathHTTP        = "net/http"
	pathContext     = "context"
	pathOtel        = "go.opentelemetry.io/otel"
	pathPropagation = "go.opentelemetry.io/otel/propagation"
	pathSDKTrace    = "go.opentelemetry.io/otel/sdk/trace"
	pathOtelHTTP    = "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	pathOtelGRPC    = "go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	pathGRPC        = "google.golang.org/grpc"
	pathAutoprop    = "go.opentelemetry.io/contrib/propagators/autoprop"
	pathB3          = "go.opentelemetry.io/contrib/propagators/b3"
	pathJaegerProp  = "go.opentelemetry.io/contrib/propagators/jaeger"
	pathOTProp      = "go.opentelemetry.io/contrib/propagators/ot"
	pathXRayProp    = "go.opentelemetry.io/contrib/propagators/aws/xray"
	pathChi         = "github.com/go-chi/chi/v5"
	pathChiOld      = "github.com/go-chi/chi"
	pathGorilla     = "github.com/gorilla/mux"
)

// defaultName is the package name Go uses for an import path without an
// alias, for the paths whose name differs from the last path element.
var defaultName = map[string]string{
	pathSDKTrace: "trace",
	pathChi:      "chi",
	pathGRPC:     "grpc",
}

func importName(path string) string {
	if n, ok := defaultName[path]; ok {
		return n
	}
	p := path
	// A major version suffix such as /v5 is not the package name.
	if i := strings.LastIndex(p, "/"); i >= 0 {
		last := p[i+1:]
		if len(last) > 1 && last[0] == 'v' && strings.Trim(last[1:], "0123456789") == "" {
			p = p[:i]
		}
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	p = strings.TrimPrefix(p, "go-")
	if i := strings.IndexAny(p, ".-"); i >= 0 {
		p = p[:i]
	}
	return p
}

// instrumentation reports whether calls into this package add tracing to an
// HTTP or gRPC client, server or router. Any mention of one of these in a
// handler, transport or option makes tracesplit treat it as instrumented.
func instrumentation(path string) bool {
	switch path {
	case pathOtelHTTP, pathOtelGRPC,
		"github.com/riandyrn/otelchi",
		"go.opentelemetry.io/contrib/instrumentation/github.com/gorilla/mux/otelmux",
		"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin",
		"go.opentelemetry.io/contrib/instrumentation/github.com/labstack/echo/otelecho",
		"go.opentelemetry.io/contrib/instrumentation/github.com/emicklei/go-restful/otelrestful",
		"go.opentelemetry.io/contrib/instrumentation/net/http/httptrace/otelhttptrace":
		return true
	}
	// Other tracers carry their own propagation. tracesplit doesn't judge
	// them and stays quiet.
	return strings.Contains(path, "dd-trace-go") ||
		strings.HasPrefix(path, "go.opencensus.io/plugin/") ||
		strings.Contains(path, "/otelhttp") || strings.Contains(path, "/otelgrpc")
}

// launcher reports whether a package is a known setup helper that installs
// a tracer provider and a propagator for the program. A program that uses one
// is not checked for a missing propagator.
func launcher(path string) bool {
	switch {
	case strings.HasPrefix(path, "github.com/honeycombio/otel-config-go"),
		strings.HasPrefix(path, "github.com/uptrace/uptrace-go"),
		strings.HasPrefix(path, "github.com/lightstep/otel-launcher-go"),
		strings.HasPrefix(path, "go.opentelemetry.io/contrib/otelconf"),
		strings.HasPrefix(path, "go.opentelemetry.io/contrib/config"):
		return true
	}
	return false
}

// usesOtel reports whether an import path belongs to OpenTelemetry Go.
func usesOtel(path string) bool {
	return path == pathOtel || strings.HasPrefix(path, pathOtel+"/") ||
		strings.HasPrefix(path, "go.opentelemetry.io/contrib/")
}

// traceFormats are the formats that carry a trace ID between services.
var traceFormats = map[string]bool{
	"tracecontext": true, "b3": true, "jaeger": true, "xray": true, "ottrace": true,
}

// buildTimeTools rewrite a program's code while it is built and add the
// instrumentation then, so its source says nothing about it. A module whose
// go.mod names one is not checked.
var buildTimeTools = []string{
	"go.opentelemetry.io/otelc",
	"github.com/DataDog/orchestrion",
	"github.com/alibaba/loongsuite-go-agent",
	"github.com/alibaba/opentelemetry-go-auto-instrumentation",
}

func buildTimeTool(gomod []byte) string {
	for _, line := range strings.Split(string(gomod), "\n") {
		for _, f := range strings.Fields(line) {
			for _, tool := range buildTimeTools {
				if f == tool || strings.HasPrefix(f, tool+"/") {
					return tool
				}
			}
		}
	}
	return ""
}
