# Real service code

Unchanged copies of the non-test Go files and `go.mod` of four services from two public demo repositories, used by `tests/real_test.go`. Test files, Dockerfiles and other files were left out. The copies keep their license headers; the full licenses are next to this file.

| Directory | Source | Commit | License |
|---|---|---|---|
| `gcp-frontend/` | GoogleCloudPlatform/microservices-demo, `src/frontend` | bf5eb8237cf98aa42c3c94fd331c038738843646 (2026-12-15) | Apache-2.0, `LICENSE-microservices-demo` |
| `gcp-checkoutservice/` | GoogleCloudPlatform/microservices-demo, `src/checkoutservice` | same | Apache-2.0 |
| `oteldemo-product-catalog/` | open-telemetry/opentelemetry-demo, `src/product-catalog` | 5fe120f9f1121404515eea3ff7b4382a5dca4e06 (2026-12-16) | Apache-2.0, `LICENSE-opentelemetry-demo` |
| `oteldemo-checkout/` | open-telemetry/opentelemetry-demo, `src/checkout` | same | Apache-2.0 |

What tracesplit reports, checked by reading the code:

- `gcp-frontend`: `chatBotHandler` in `handlers.go` builds its request to the shopping assistant service with `http.NewRequest` and sends it with `http.DefaultClient`, inside a handler that has `r.Context()`. The rest of the frontend uses `otelhttp` and `otelgrpc`. That request carries no trace header. `deployment_details.go` creates `&http.Client{}` for the GCE metadata client; it calls the metadata server, not a traced service, so it loses a client span but splits no trace.
- `gcp-checkoutservice` and `oteldemo-product-catalog`: set a TraceContext and Baggage propagator and use `otelgrpc` on clients and servers. tracesplit stays quiet.
- `oteldemo-checkout`: its `go.mod` has `tool go.opentelemetry.io/otelc/tool/cmd/otelc`, and its Dockerfile builds with `go tool otelc go build`, which adds instrumentation at build time. The source alone has no `otelgrpc`, so tracesplit skips it and exits 3 rather than reporting problems or a clean result.
