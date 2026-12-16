# 2. Quiet when unsure

Date: 2026-12-16

## Context
tracesplit reads syntax without types. It can't always tell what a variable holds: a client returned by a helper in another module, a handler wrapped by custom middleware, a mux passed to a function that registers routes.

## Decision
Every value is instrumented, plain or unknown. Only a value that resolves to a known plain form gives a finding. Unknown values give nothing.

## Consequences
tracesplit misses some breaks, and the README and skill say so. What it reports can be checked by reading the line. On the real services tested, every finding was on the line and for the reason given.
