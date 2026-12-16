# tracesplit: find where OpenTelemetry traces break between Go services

[![CI](https://github.com/GillMacedo/tracesplit/actions/workflows/ci.yml/badge.svg)](https://github.com/GillMacedo/tracesplit/actions/workflows/ci.yml) [![MIT license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**A Claude Code skill and Go CLI for Go developers who use OpenTelemetry and see one request show up as several separate traces in Jaeger, Grafana Tempo, Honeycomb or another backend. It reads your Go source and reports where the trace breaks: no global propagator (`otel.SetTextMapPropagator` never called), a propagator with only baggage or only B3 when the other services use W3C `traceparent`, `http.Client`s without `otelhttp.NewTransport`, `http.Get` and `http.NewRequest` in handlers, servers and ServeMux routes without `otelhttp.NewHandler`, and gRPC connections and servers without the `otelgrpc` stats handler.**

A trace only stays whole across services if every hop does its part. The calling program needs a global propagator with a trace format, the outgoing request has to carry the incoming request's context, the client has to be instrumented so it writes the `traceparent` header, and the server has to be instrumented so it reads it. Miss one and the next service starts a new trace. Nothing fails and nothing is logged: you see a root span where you expected a child, or a service that seems to be called by nobody. The most common cause is easy to miss: in OpenTelemetry Go the global propagator does nothing until you set one, so a program can create spans and export them perfectly while never sending or reading a single trace header.

`tracesplit` reads the Go source of your services (a module, a monorepo, or one program inside one), follows how each program sets up tracing and builds its clients and servers, and reports each place where the context is lost, with the fix. It reads syntax only: it doesn't build or run your code and doesn't need the module cache. When it can't follow a value it stays quiet, and when it can't trust the input it refuses to give a result.

## What you can ask Claude

- "Our checkout service's spans show up as separate traces in Tempo instead of under the API gateway. Why?"
- "Is OpenTelemetry tracing set up correctly in this Go service?"
- "Review the tracing changes in this pull request before I merge it."
- "Jaeger shows the inventory service as a root span every time. What is missing?"
- "We moved this team's service to B3 headers. Will traces still connect to the others?"

## Install

As a Claude Code plugin:

    claude plugin marketplace add GillMacedo/tracesplit
    claude plugin install tracesplit@tracesplit-marketplace

Or as a CLI with Go 1.22 or newer. It has no dependencies:

    go run github.com/GillMacedo/tracesplit/plugin/scripts@v0.1.0 ./...

Pass directories, not package patterns: `tracesplit .` reads the module in the current directory, and `tracesplit ./cmd/api` reads the whole module and reports only that program. From a clone, use `go run ./plugin/scripts DIR`, or `sh plugin/scripts/run.sh DIR` from any folder.

### Check pull requests with GitHub Actions

For a Go module at the repository root, save this as `.github/workflows/tracesplit.yml`:

```yaml
name: tracesplit
on: pull_request
permissions:
  contents: read
jobs:
  tracesplit:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e # v7.0.0
        with:
          go-version: stable
      - run: go run github.com/GillMacedo/tracesplit/plugin/scripts@v0.1.0 -fail .
```

With `-fail`, findings fail the job. Exit 3 means tracesplit couldn't read or trust the input. That should fail the job too. `go run` reports either failure as exit 1.

## Example

`examples/shop` is a made-up set of seven services with one mistake each. `examples/fixed` is the same services corrected. All fourteen are real programs that build against OpenTelemetry Go v1.48.0, otelhttp and otelgrpc v0.73.0 and grpc-go v1.86.0.

    $ go run ./plugin/scripts examples/shop
    tracesplit: read 1 module, 8 packages and 8 files. 7 programs use OpenTelemetry.
    10 problems.

      example.com/shop/cmd/billing: otel.SetTracerProvider at
      examples/shop/cmd/billing/main.go:21; propagator: none (the global default
      does nothing)
      example.com/shop/cmd/inventory: otel.SetTracerProvider at
      examples/shop/internal/telemetry/telemetry.go:21; propagator: baggage,
      tracecontext
      example.com/shop/cmd/ledger: otel.SetTracerProvider at
      examples/shop/internal/telemetry/telemetry.go:21; propagator: baggage,
      tracecontext
      example.com/shop/cmd/reviews: otel.SetTracerProvider at
      examples/shop/cmd/reviews/main.go:22; propagator: baggage
      example.com/shop/cmd/search: otel.SetTracerProvider at
      examples/shop/cmd/search/main.go:23; propagator: b3
      example.com/shop/cmd/shipping: otel.SetTracerProvider at
      examples/shop/internal/telemetry/telemetry.go:21; propagator: baggage,
      tracecontext
      example.com/shop/cmd/storefront: otel.SetTracerProvider at
      examples/shop/internal/telemetry/telemetry.go:21; propagator: baggage,
      tracecontext

    NO-PROPAGATOR  examples/shop/cmd/billing/main.go:21
      The program installs an OpenTelemetry SDK tracer provider but never calls
      otel.SetTextMapPropagator, and the global propagator does nothing until it is
      set. otelhttp and otelgrpc then neither read nor write trace headers: each
      request this program serves starts a new trace, and the services it calls
      start their own. Fix: next to otel.SetTracerProvider, call
      otel.SetTextMapPropagator with propagation.NewCompositeTextMapPropagator(
      propagation.TraceContext{}, propagation.Baggage{}).

    PLAIN-ROUTE  examples/shop/cmd/inventory/main.go:23
      Other routes on this ServeMux are wrapped with otelhttp, but the route
      "/reserve" is not. Requests to it don't read the caller's trace context, so
      its spans and calls begin new traces. Fix: wrap this handler with
      otelhttp.NewHandler too, or wrap the whole mux once.

    PLAIN-GRPC-SERVER  examples/shop/cmd/ledger/main.go:36
      grpc.NewServer has no otelgrpc stats handler or interceptor among its options,
      so it never reads the trace context callers send. Spans started in its methods
      begin new traces. Fix: add grpc.StatsHandler(otelgrpc.NewServerHandler()).

    NO-TRACE-FORMAT  examples/shop/cmd/reviews/main.go:23
      The global propagator only carries baggage, which holds no trace ID. otelhttp
      and otelgrpc send and read no trace context, so every service starts a new
      trace. Fix: add propagation.TraceContext{} to the composite propagator.

    MISMATCH  examples/shop/cmd/search/main.go:24
      This program propagates traces only as b3, and the other programs here use
      other formats: example.com/shop/cmd/inventory (tracecontext);
      example.com/shop/cmd/ledger (tracecontext); example.com/shop/cmd/shipping
      (tracecontext); example.com/shop/cmd/storefront (tracecontext). When they call
      each other the callee finds no trace header it reads and starts a new trace.
      Fix: use the same format everywhere, or add propagation.TraceContext{} to this
      composite propagator so both are sent and read.

    PLAIN-SERVER  examples/shop/cmd/shipping/main.go:22
      This http.Server serves a handler with no OpenTelemetry middleware, so
      incoming traceparent headers are never read. Spans started in its handlers,
      and calls they make, begin new traces. Fix: wrap the handler with
      otelhttp.NewHandler(handler, "server"), or use the otel middleware of your
      router.

    PLAIN-CLIENT  examples/shop/cmd/storefront/main.go:27
      This http.Client's transport has no OpenTelemetry instrumentation, so requests
      sent with it carry no traceparent header and get no client span. Any service
      it calls starts a new trace. Fix: set Transport: otelhttp.NewTransport(base),
      where base is the transport used now (http.DefaultTransport if none is set).

    PLAIN-GRPC-CLIENT  examples/shop/cmd/storefront/main.go:29
      grpc.NewClient has no otelgrpc stats handler or interceptor among its options,
      so calls on this connection send no trace context and the server starts a new
      trace. Fix: add grpc.WithStatsHandler(otelgrpc.NewClientHandler()).

    PLAIN-CLIENT  examples/shop/cmd/storefront/main.go:37
      http.Get uses http.DefaultClient, whose transport has no OpenTelemetry
      instrumentation, and it takes no context. The request carries no traceparent
      header and gets no client span, so the service it calls starts a new trace.
      Fix: build the request with http.NewRequestWithContext(ctx, ...) and send it
      with a client whose Transport is otelhttp.NewTransport(http.DefaultTransport).

    NO-CONTEXT  examples/shop/cmd/storefront/main.go:46
      http.NewRequest gives the request context.Background(), although this function
      has the caller's context. otelhttp starts the client span from the request's
      context, so the span and the traceparent header it sends begin a new trace.
      Fix: http.NewRequestWithContext(ctx, ...), with the context of the incoming
      request.

### Each of these really splits a trace

`make replay` builds both sets of services, starts the storefront and one downstream service at a time, sends one request, and compares the trace ID of the storefront's server span with every span the other service wrote. Each problem above splits the trace, and each fixed version keeps it whole. This is the start and end of the recorded run in `tests/replay/output.txt`:

    $ head -5 tests/replay/output.txt
    storefront  downstream       request    expected  result
    shop        fixed/inventory  /product   split     split
        PLAIN-CLIENT (http.Get): 1 storefront spans, 2 inventory spans, 2 of them outside the storefront's trace, 2 trace IDs in all
    shop        fixed/inventory  /cart      split     split
        PLAIN-CLIENT (client without otelhttp): 1 storefront spans, 2 inventory spans, 2 of them outside the storefront's trace, 2 trace IDs in all

    $ tail -3 tests/replay/output.txt
    fixed       fixed/reviews    /reviews   whole     whole
        control: 2 storefront spans, 2 reviews spans, 0 of them outside the storefront's trace, 1 trace IDs in all
    all 18 scenarios behaved as expected

### Correct setup stays quiet

`go run` turns every failing exit code into 1, so these use `run.sh` to show the real one:

    $ sh plugin/scripts/run.sh -fail examples/fixed 2>&1 | head -2; sh plugin/scripts/run.sh -fail examples/fixed > /dev/null; echo "exit $?"
    tracesplit: read 1 module, 8 packages and 8 files. 7 programs use OpenTelemetry.
    No place found where a trace breaks.
    exit 0

### Real services

The frontend of Google's Online Boutique demo (GoogleCloudPlatform/microservices-demo, copied unchanged into `tests/testdata/real/` with its license) uses otelhttp and otelgrpc everywhere except two places:

    $ go run ./plugin/scripts tests/testdata/real/gcp-frontend | grep -E '^[A-Z-]+  '
    PLAIN-CLIENT  tests/testdata/real/gcp-frontend/deployment_details.go:38
    NO-CONTEXT  tests/testdata/real/gcp-frontend/handlers.go:465
    PLAIN-CLIENT  tests/testdata/real/gcp-frontend/handlers.go:472

Lines 465 and 472 are in `chatBotHandler`, which posts to the shopping assistant service with `http.NewRequest` and `http.DefaultClient` from inside a handler, so that request carries no trace header. Line 38 creates a client for the GCE metadata server: it loses a client span but calls no traced service, so it splits nothing. tracesplit reports both kinds; read the line to tell them apart.

Two correctly instrumented services from the same demos stay quiet:

    $ go run ./plugin/scripts tests/testdata/real/gcp-checkoutservice tests/testdata/real/oteldemo-product-catalog
    tracesplit: read 2 modules, 6 packages and 10 files. 2 programs use
    OpenTelemetry. No place found where a trace breaks.

      github.com/GoogleCloudPlatform/microservices-demo/src/checkoutservice:
      otel.SetTracerProvider at tests/testdata/real/gcp-checkoutservice/main.go:176;
      propagator: baggage, tracecontext
      github.com/opentelemetry/opentelemetry-demo/src/product-catalog:
      otel.SetTracerProvider at
      tests/testdata/real/oteldemo-product-catalog/otel.go:50; propagator: baggage,
      tracecontext

### Input it can't trust

A file cut off partway, a file holding saved `go build` output, a damaged `go.mod`, or a missing package of the module gives no result and exit 3, with or without `-fail`:

    $ sh plugin/scripts/run.sh -fail examples/testdata/cut 2>&1; echo "exit $?"
    tracesplit: can't trust this input, so there is no result:
      examples/testdata/cut/main.go: does not parse as Go (examples/testdata/cut/main.go:30:2: expected 1 expression). A cut-off file, a merge conflict or saved error output gives no trustworthy result
    exit 3

    $ sh plugin/scripts/run.sh -fail examples/testdata/failed-build 2>&1; echo "exit $?"
    tracesplit: can't trust this input, so there is no result:
      examples/testdata/failed-build/main.go: does not parse as Go (examples/testdata/failed-build/main.go:1:1: illegal character U+0023 '#'). A cut-off file, a merge conflict or saved error output gives no trustworthy result
    exit 3

The OpenTelemetry demo's checkout service is instrumented at build time with `go tool otelc go build`, so its source has no otelgrpc. tracesplit skips it rather than reporting it:

    $ sh plugin/scripts/run.sh -fail tests/testdata/real/oteldemo-checkout 2>&1; echo "exit $?"
    tracesplit: read 1 module, 5 packages and 6 files. 1 program is instrumented at build time (see go.mod), which tracesplit can't see in the source, and no other program uses OpenTelemetry. Nothing was checked.
    exit 3

## What it reports

| Code | Where | What breaks |
|---|---|---|
| `NO-PROPAGATOR` | `otel.SetTracerProvider` with an SDK provider, and no `otel.SetTextMapPropagator` in code the program runs | No trace header is sent or read by otelhttp or otelgrpc |
| `NO-TRACE-FORMAT` | the propagator carries only baggage | Same, with a propagator set |
| `MISMATCH` | this program's trace formats (for example only `b3.New()`) share none with the other programs read together | Calls between them start new traces |
| `PLAIN-CLIENT` | `http.Client{}` without `otelhttp.NewTransport`, or `http.Get`, `http.Post` and `http.DefaultClient` in a function that has the caller's context | No `traceparent` header, no client span |
| `NO-CONTEXT` | `http.NewRequest`, `http.Get` with an instrumented default transport, or `NewRequestWithContext(context.Background(), ...)` in a function with a `context.Context` or `*http.Request` parameter | The client span and header start a new trace |
| `PLAIN-SERVER` | `http.ListenAndServe`, `http.Serve`, the TLS forms or `http.Server{Handler: ...}` with a ServeMux, chi or gorilla/mux router or handler that has no otel middleware | Incoming headers are never read |
| `PLAIN-ROUTE` | a ServeMux where some routes are wrapped with otelhttp and this one isn't | Requests to that route start new traces |
| `PLAIN-GRPC-CLIENT` | `grpc.NewClient`, `grpc.Dial` or `grpc.DialContext` without `otelgrpc.NewClientHandler` or an otelgrpc interceptor | No trace context in the call metadata |
| `PLAIN-GRPC-SERVER` | `grpc.NewServer` without `otelgrpc.NewServerHandler` or an otelgrpc interceptor | Incoming trace context is never read |

Flags: `-fail` exits 1 when there are findings, `-json` prints JSON, `-tags` adds build tags, and `-goos` and `-goarch` (default linux/amd64) choose files by build constraints. Exit codes: 0 done, 1 findings with `-fail`, 2 bad usage, 3 input that can't be trusted or nothing to check.

## What it doesn't do

- It reads syntax, without types. It follows names inside a function, package-level vars, struct fields and the return values of functions in your tree. It doesn't follow values through function parameters, so a mux or client passed to a helper is unknown, and unknown gives no finding. It can miss breaks; what it reports, you can check by reading the line.
- It covers `net/http`, ServeMux, chi and gorilla/mux routers, and grpc-go. It doesn't yet check gin, echo or fiber servers, HTTP libraries such as resty, message queues (Kafka, NATS, SQS), or goroutines that drop the context. Other tracers (Datadog's dd-trace-go, OpenCensus) count as instrumented and aren't judged.
- It can't see instrumentation added outside the source. Modules whose `go.mod` names otelc, Orchestrion or the Alibaba Go agents are skipped. eBPF auto-instrumentation (OpenTelemetry Go auto-instrumentation, OBI, Beyla) can't be seen at all, so tracesplit's findings don't apply to programs that use it.
- It doesn't judge a propagator it can't follow, a tracer provider that isn't the OpenTelemetry SDK's, or programs set up by a launcher library (Honeycomb's otel-config-go, uptrace-go, otelconf).
- `MISMATCH` compares the programs you pass in one run. It can't know which of them call each other, or about services in other repositories or languages.

## Tested on

- **Real programs.** Every rule was replayed with the example services on OpenTelemetry Go v1.48.0, otelhttp and otelgrpc v0.73.0, the B3 propagator v1.48.0 and grpc-go v1.86.0, on linux/arm64 with Go 1.27.4: ten scenarios that split a trace and eight controls that stay whole (`make replay`, output in `tests/replay/output.txt`). CI runs the replay again on linux/amd64.
- **Real code.** Online Boutique's frontend and checkoutservice, and the OpenTelemetry demo's product-catalog and checkout, at the commits in `tests/testdata/real/README.md`. Every finding was checked by reading the code. Jaeger's HotROD example (examples/hotrod at commit abd0aa6) was also run and stayed quiet; it isn't stored here.
- **Input it must refuse.** Empty, garbage, cut-off, conflicted and build-output versions of Go files and go.mod, a missing in-module package, mixed package names, and trees with nothing to check, each with and without `-fail`.
- **Not tested.** Traces sent to a real backend (the replay reads the stdout exporter's spans), gRPC streaming calls, the chi and gorilla/mux middleware at run time, the launcher libraries, Orchestrion and the Alibaba agents, Windows, and Go versions before 1.22.

## FAQ

**Why does each of my Go services show up as its own trace?**
Usually one of three things: the program never calls `otel.SetTextMapPropagator`, the outgoing request doesn't carry the incoming request's context, or the client or server isn't wrapped by otelhttp or otelgrpc. tracesplit checks all three.

**Doesn't OpenTelemetry Go set a W3C propagator by default?**
No. `otel.GetTextMapPropagator()` returns a propagator that does nothing until you call `otel.SetTextMapPropagator`. Spans are still created and exported, so the problem only shows up as broken traces. The replay shows it with v1.48.0.

**Why is `http.NewRequest` a problem when the client uses `otelhttp.NewTransport`?**
otelhttp starts the client span from the request's context. `http.NewRequest` uses `context.Background()`, so the span has no parent and the header it sends carries a new trace ID. Use `http.NewRequestWithContext(r.Context(), ...)`.

**Does it replace `noctx` or `contextcheck` in golangci-lint?**
No. `noctx` flags HTTP requests without a context everywhere, for any reason. tracesplit only reports a missing context where it splits a trace, and it also checks propagators, transports, servers and gRPC, which those linters don't.

**My service uses eBPF auto-instrumentation. Can I use this?**
Its findings don't apply: the instrumentation isn't in the source. See "What it doesn't do".

**Does it send my code anywhere?**
No. It reads files and prints a report. It makes no network calls.

## Contributing

Contributions are welcome, from people and from people working with AI agents. See [CONTRIBUTING.md](CONTRIBUTING.md). Good first issues are [listed here](https://github.com/GillMacedo/tracesplit/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22).

### How pull requests work

1. **Open a PR.** Fork the repo, work on a branch, and keep it to one change. Write a title that says what changes for users, because it becomes the changelog line: `feat:` goes under Added and `fix:` under Fixed.
2. **Automatic check.** Code changes need tests, and `make test` must pass. Changes over 30 lines need a linked open issue (`Closes #<number>`), and a PR can have at most 800 changed lines. If something is missing, a comment tells you what to fix.
3. **Review.** Claude reviews each PR automatically. Code PRs also get a security review and are tested in a sandbox. The review then merges the PR or asks for changes, and a small problem may become a follow-up issue instead. A PR with no new commit 14 days after a change request is closed, and you can reopen it. PRs that change CI, agent settings, npm or Python dependencies, vendored code or build files can't be merged this way, and a comment says so. The same goes for anything the security review doesn't clear.
4. **Release.** A merge that changes what users install becomes a new version within about two hours, with a GitHub Release and, if the project has one, its npm package. Docs and CI changes wait for the next release.

## AI disclosure

This project was largely generated with Claude Code and reviewed by its maintainer.

## About me

I'm Giulliano Macedo, and I build developer tools at GoTech Solutions. Follow along or get in touch:

- GitHub: [GillMacedo](https://github.com/GillMacedo)
- LinkedIn: [giulliano](https://www.linkedin.com/in/giulliano/)
- X: [@giumacedo](https://x.com/giumacedo)

If `tracesplit` saved you some prompts, a star helps others find it.

---

Built by [Giulliano Macedo](https://github.com/GillMacedo), GoTech Solutions · [LinkedIn](https://www.linkedin.com/in/giulliano/) · [X](https://x.com/giumacedo)

