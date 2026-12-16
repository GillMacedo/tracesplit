# tracesplit plugin

This plugin adds the `finding-split-traces` skill to Claude Code. When you ask why a Go service's spans show up as their own trace in Jaeger, Tempo, Honeycomb or another backend instead of under the caller, why `traceparent` headers aren't sent or read, or ask for a review of OpenTelemetry setup in Go code, Claude runs the bundled `scripts/run.sh`, which builds tracesplit from the Go files next to it. tracesplit reads Go source and reports the places where a trace breaks in two. It needs Go 1.22 or newer and doesn't need the module cache or network. See the repository README for examples and limits.

Install it with:

    claude plugin marketplace add GillMacedo/tracesplit
    claude plugin install tracesplit@tracesplit-marketplace
