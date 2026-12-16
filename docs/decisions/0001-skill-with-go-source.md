# 1. A skill with a bundled Go program

Date: 2026-12-16

## Context
The question "why is this trace split?" comes up while someone is looking at Go code with an agent. Answering it needs a deterministic reading of the code that an agent can run and quote, not a guess. It doesn't need a long-running server or state.

## Decision
Ship a Claude Code skill whose `run.sh` builds a standard-library Go program from source and runs it on the user's code. The same program works as a CLI with `go run`.

## Consequences
No MCP server, no binary downloads and no dependencies. Users need Go 1.22 or newer, which anyone with a Go service has.
