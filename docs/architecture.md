# Architecture

tracesplit is one Go program in `plugin/scripts/`, standard library only. The plugin ships its source and `run.sh` builds it on first use, so there is no binary to download.

## Steps

1. **Load** (`load.go`). Walk each directory given, find every `go.mod`, and if a directory is inside a module, read the whole module too, so a program's shared packages are seen. Parse every non-test `.go` file, then keep the files the build context includes (`-goos`, `-goarch`, `-tags`, default linux/amd64, so the answer doesn't depend on the machine). Anything that would make `go build` fail is an input problem and ends the run with exit 3: a file that doesn't parse, a damaged go.mod, two package names in one directory, or an import of a package from a module in the tree that isn't there.
2. **Index** (`scope.go`). For each package, record assignments per top-level function (closures included), package-level vars, struct fields set anywhere, and functions by name. This is how `Handler: h` is followed to `h := otelhttp.NewHandler(mux, ...)`.
3. **Programs** (`check.go`, `classify.go`). Each `package main` under a requested directory is a program. Its reach is every package in the tree it imports. Within that, the functions it can run are found from `main`, `init` and package var initializers, by name. A program that imports nothing from OpenTelemetry is listed and not checked, and one in a module with build-time instrumentation is skipped.
4. **Classify**. A transport, handler, mux or gRPC option list is `instr` if any part of it mentions an instrumentation package, `plain` if it resolves to a known plain form (`&http.Transport{}`, `http.DefaultTransport`, `nil`, a ServeMux whose every visible route is plain and which doesn't escape the function, a grpc option without otelgrpc), and `unknown` otherwise. Only `plain` produces a finding.
5. **Rules**. Setup rules look at `otel.SetTracerProvider`, `sdktrace.NewTracerProvider` and `otel.SetTextMapPropagator` and the formats in the propagator. Client rules look at `http.Client` literals, `http.Get` and friends, `http.DefaultClient`, `http.NewRequest`, `http.NewRequestWithContext(context.Background(), ...)` and grpc dial calls. A missing context is only reported where an enclosing function has a named `context.Context` or `*http.Request` parameter. Server rules look at `http.ListenAndServe`, `http.Serve`, the TLS forms and `http.Server` literals, and routes of a ServeMux that is partly wrapped.
6. **Report** (`main.go`). Findings are deduplicated by place, with the programs that reach them, and printed as text or JSON.

## Why syntax only

Type checking needs every dependency's source or export data, which means the module cache, network or a build. Reading syntax works on any checkout, in CI before `go mod download`, and on a laptop without the project's toolchain. The cost is precision, which tracesplit pays by staying quiet when it can't follow a value (see `docs/decisions/0002-quiet-when-unsure.md`).
