# 4. Skip modules instrumented at build time

Date: 2026-12-16

## Context
The OpenTelemetry demo's checkout service has no otelgrpc in its source and is built with `go tool otelc go build`, which adds the instrumentation during the build. Read as source, it looks completely uninstrumented, and tracesplit first reported three false problems there.

## Decision
A module whose go.mod names a known build-time instrumentation tool (otelc, Orchestrion, the Alibaba Go agents) is skipped and listed as such. If nothing else is left to check, the run exits 3.

## Consequences
Programs instrumented by eBPF agents at run time can't be seen from source or go.mod. The README says tracesplit's results don't apply to them.
