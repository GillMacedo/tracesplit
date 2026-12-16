# Sources

What tracesplit assumes about each package, and where that was checked. Versions are the ones read on 2026-12-16 and used by `make replay`.

## OpenTelemetry Go, go.opentelemetry.io/otel v1.48.0
- `otel.GetTextMapPropagator` returns a no-op propagator until `otel.SetTextMapPropagator` is called (`propagation.go`: "If none is set, a No-Op TextMapPropagator is returned"; `internal/global/propagator.go` returns an empty composite). Replayed: `NO-PROPAGATOR` in `tests/replay`.
- `propagation.TraceContext{}` carries `traceparent`; `propagation.Baggage{}` carries only `baggage`. Replayed: `NO-TRACE-FORMAT`.
- `sdk/trace.NewTracerProvider` is the SDK provider that `NO-PROPAGATOR` requires before it reports anything.

## otelhttp, go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.73.0
- The default configuration takes its propagator from `otel.GetTextMapPropagator()` (`config.go`), and `WithPropagators` overrides it per handler or transport.
- `NewTransport` injects the trace context of the request's context into the headers (`transport.go`, `Inject(ctx, propagation.HeaderCarrier(r.Header))`). A request built with `http.NewRequest` has `context.Background()`, so its span starts a new trace. Replayed: `NO-CONTEXT`.
- `NewHandler` and `NewMiddleware` extract the incoming context (`handler.go`, `Extract(r.Context(), ...)`). A handler without them reads nothing. Replayed: `PLAIN-SERVER`, `PLAIN-ROUTE`.
- v0.73.0 no longer has `otelhttp.Get`, `otelhttp.Post` and `otelhttp.DefaultClient`; older versions did, and any call into otelhttp counts as instrumented.

## otelgrpc, go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc v0.73.0, with google.golang.org/grpc v1.86.0
- `NewClientHandler` and `NewServerHandler` are stats handlers set with `grpc.WithStatsHandler` and `grpc.StatsHandler`. Without them the connection sends and reads no trace context. Replayed: `PLAIN-GRPC-CLIENT`, `PLAIN-GRPC-SERVER`. Older versions' interceptors (`UnaryClientInterceptor` and so on) count as instrumented too.

## Propagators in go.opentelemetry.io/contrib/propagators v1.48.0
- `b3.New()` carries B3 headers only. A program using only B3 and one using only TraceContext don't continue each other's traces. Replayed: `MISMATCH`.
- `autoprop.NewTextMapPropagator()` with no arguments reads `OTEL_PROPAGATORS`, which defaults to `tracecontext,baggage`. tracesplit assumes the default.
- `jaeger.Jaeger{}`, `ot.OT{}` and `xray.Propagator{}` are counted as trace formats.

## Routers
- chi: `github.com/riandyrn/otelchi` middleware. gorilla/mux: `go.opentelemetry.io/contrib/instrumentation/github.com/gorilla/mux/otelmux`. Their use on a router counts as instrumented. Not replayed.

## Setup helpers that set a propagator (`launcher` in known.go)
- `github.com/honeycombio/otel-config-go`, `github.com/uptrace/uptrace-go`, `github.com/lightstep/otel-launcher-go`, `go.opentelemetry.io/contrib/otelconf` and `go.opentelemetry.io/contrib/config`. A program importing one isn't checked for `NO-PROPAGATOR`. Not replayed.

## Build-time instrumentation (`buildTimeTools` in known.go)
- `go.opentelemetry.io/otelc`: seen in open-telemetry/opentelemetry-demo `src/checkout`, whose Dockerfile runs `go tool otelc go build`. `github.com/DataDog/orchestrion` and the Alibaba Go agents work the same way, by rewriting code during `go build`. Modules naming one in go.mod are skipped.
