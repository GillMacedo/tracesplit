# 3. Unknown is never clean

Date: 2026-12-16

## Context
Earlier tools in this family reported a failed build or an unreadable file as all clear. A tree that doesn't parse, a go.mod cut off partway, or a package that isn't there can hide exactly the code that breaks a trace.

## Decision
Any input that would make `go build` fail exits 3 with the reason on stderr and nothing on stdout, with or without `-fail` and `-json`. So does a tree with nothing to check: no main package, no program importing OpenTelemetry, or only programs instrumented at build time.

## Consequences
Running on a partial checkout or the wrong directory fails loudly. Tests damage each input in turn (empty, garbage, cut off, build output, merge conflict) and check for exit 3.
