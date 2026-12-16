# tracesplit

Claude Code skill and Go CLI that reads the Go source of services using OpenTelemetry and reports where a trace breaks in two: no global propagator, a propagator without a trace format or sharing none with the other programs, HTTP and gRPC clients and servers without otelhttp or otelgrpc, ServeMux routes left unwrapped, and outgoing requests built without the caller's context.

## Architecture
`plugin/scripts/` holds the tool, standard library only, built by `run.sh` or `go run ./plugin/scripts`. `load.go` finds modules, parses files for the chosen GOOS/GOARCH and refuses input that can't be trusted. `scope.go` indexes each package's assignments, fields and functions. `classify.go` decides whether a transport, handler, mux or gRPC option list is instrumented, plain or unknown, and computes which functions a program can run. `check.go` has the rules. `known.go` lists the import paths it knows. `main.go` has flags, exit codes and output. `plugin/skills/finding-split-traces/SKILL.md` tells Claude how to use it. See `docs/architecture.md`.

## Commands
- `make test`: gofmt, vet, unit tests and integration tests in `tests/` (with `-race`). The README's `$ ` lines are run by `tests/readme_test.go`.
- `make lint`: plugin and marketplace validation
- `make demo`: run on the examples
- `make replay`: build and run the example services and compare trace IDs (needs the module cache or network)

## Conventions
- Standard library only, syntax only. tracesplit never builds, runs or type-checks the code it reads, so it needs no module cache.
- Quiet when unsure: a finding needs a value tracesplit can follow to a known plain form. Anything it can't follow is unknown and reports nothing.
- Unknown is never clean: input that can't be trusted exits 3 with no result. Every new input needs tests for its empty, garbage, cut-off and failed-build versions.
- Every rule has a scenario in `tests/replay` that shows a real trace splitting, and a fixed version that stays whole.
- Exit codes are part of the interface: 0, 1 with `-fail`, 2 usage, 3 untrusted or nothing to check.

## Do and don't
- Do say in each message what breaks, why, and the fix.
- Don't add a package to `known.go` without a source in `docs/sources.md`.
- Don't claim a finding on real code in the README without reading that code.

## Definition of done
`make test` and `make lint` pass, `make replay` passes when a rule changed, and `ROADMAP.md`, `CHANGELOG.md` and the README tables are updated when relevant.
