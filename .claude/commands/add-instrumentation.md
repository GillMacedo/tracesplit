Teach tracesplit about this instrumentation or setup package: $ARGUMENTS

1. Find the package's source or documentation that shows what it does: wraps an HTTP client or server, adds a gRPC stats handler, sets the global propagator, or rewrites code at build time. Without a source, stop and say so.
2. Add it to the right list in `plugin/scripts/known.go` (`instrumentation`, `launcher` or `buildTimeTools`) and add a line to `docs/sources.md` with the link and version.
3. Add unit tests in `plugin/scripts/tracesplit_test.go`: a program using it correctly (quiet) and, if it can be misused, one that misuses it (a finding).
4. If the behavior can be run, add a scenario to `tests/replay/main.go` and the examples, and run `make replay`.
5. Update `CHANGELOG.md`, then run `make test`.
