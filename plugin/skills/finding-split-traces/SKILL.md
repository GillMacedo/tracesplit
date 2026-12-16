---
name: finding-split-traces
description: Finds where OpenTelemetry traces break between Go services. Use when the user asks why a Go service's spans appear as separate traces (root spans, orphan or disconnected traces) in Jaeger, Tempo, Honeycomb, Datadog or another backend instead of under the caller, why traceparent or b3 headers aren't sent or read, whether otelhttp or otelgrpc is wired up correctly, or asks for a review of OpenTelemetry tracing setup in Go code or a pull request that touches HTTP clients, servers, gRPC connections or the tracer setup.
---

# Finding where traces split

A trace stays whole across services only when every hop does its part: the caller's program has a global propagator with a trace format, the outgoing request is built from the incoming request's context, the client's transport (or gRPC connection) is instrumented so it writes the trace header, and the callee's server is instrumented so it reads it. Miss any one and the callee starts a new trace, with no error anywhere. In OpenTelemetry Go the global propagator does nothing until `otel.SetTextMapPropagator` is called, which is the most common cause.

## Run the tool

tracesplit reads Go source. Point it at a module, or at a program inside one (it then reads the whole module and reports that program):

    sh "${CLAUDE_PLUGIN_ROOT}/scripts/run.sh" .
    sh "${CLAUDE_PLUGIN_ROOT}/scripts/run.sh" ./cmd/api

Add `-json` for structured output, `-tags a,b` for build tags, and `-goos`/`-goarch` if the program is built for something other than linux/amd64.

Exit codes: 0 done, 1 with `-fail` when there are findings, 2 bad usage, 3 the input can't be trusted or there is nothing to check. With exit 3, show the user the reason (a file that doesn't parse, a cut-off or conflicted go.mod, a missing in-module package, no program that imports OpenTelemetry, or a module instrumented at build time) and stop. Never report a clean result from an exit 3 run.

## Read the result

The first lines say, per program, where the tracer provider is installed and which propagation formats the program uses. Then:

- `NO-PROPAGATOR`: the program installs an SDK tracer provider and never sets a propagator.
- `NO-TRACE-FORMAT`: the propagator carries only baggage.
- `MISMATCH`: this program's trace formats (for example only B3) share nothing with the other programs in the tree.
- `PLAIN-CLIENT`: an `http.Client` without `otelhttp.NewTransport`, or `http.Get`/`http.DefaultClient` in code that has the caller's context.
- `NO-CONTEXT`: `http.NewRequest`, `http.Get` or `context.Background()` where the function has a `context.Context` or `*http.Request`.
- `PLAIN-SERVER`: `http.ListenAndServe`, `http.Serve` or `http.Server` with a handler that has no otel middleware.
- `PLAIN-ROUTE`: some routes of a ServeMux are wrapped with otelhttp and this one isn't.
- `PLAIN-GRPC-CLIENT` and `PLAIN-GRPC-SERVER`: no otelgrpc stats handler or interceptor.

## Then

1. Open each reported line and confirm it is on a request path. A `PLAIN-CLIENT` that only calls an outside API (a cloud metadata server, a payment provider) loses a client span but splits no trace of yours; say so.
2. Suggest the fix from the message, as a small diff. Ask before editing files.
3. If the user's symptom isn't explained by any finding, check what tracesplit doesn't cover (below) before saying the setup is fine.

## Don't

- Don't say tracing is set up correctly because tracesplit found nothing. It reads source by syntax only, stays quiet when it can't follow a value, covers net/http, ServeMux, chi, gorilla/mux and grpc-go, and doesn't check gin, echo, fiber, message queues, goroutines that drop the context, or other languages.
- Don't trust its result for programs instrumented outside the source: eBPF auto-instrumentation, or build-time tools it doesn't know. It skips modules whose go.mod names otelc, Orchestrion or the Alibaba Go agent.
