# Changelog

All notable changes are documented here, in [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format. This project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-16

### Added
- `NO-PROPAGATOR`: a program installs an OpenTelemetry SDK tracer provider and never calls `otel.SetTextMapPropagator`.
- `NO-TRACE-FORMAT` and `MISMATCH`: a propagator with only baggage, or trace formats no other program in the tree shares.
- `PLAIN-CLIENT`, `NO-CONTEXT`: `http.Client` without `otelhttp.NewTransport`, `http.Get` and `http.DefaultClient` in request code, `http.NewRequest` and `context.Background()` where the caller's context is available.
- `PLAIN-SERVER`, `PLAIN-ROUTE`: `net/http` servers, ServeMux, chi and gorilla/mux routers without otel middleware, and routes left out when others are wrapped.
- `PLAIN-GRPC-CLIENT`, `PLAIN-GRPC-SERVER`: grpc-go connections and servers without an otelgrpc stats handler or interceptor.
- Skips modules instrumented at build time (otelc, Orchestrion, the Alibaba Go agent).
- Exit code 3, with no result, for files that don't parse, damaged go.mod files, missing in-module packages and trees with nothing to check.
- `-fail`, `-json`, `-tags`, `-goos` and `-goarch` flags, and the `finding-split-traces` Claude Code skill.
