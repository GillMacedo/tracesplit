# Examples

- `shop/` is a made-up set of seven services with one trace-splitting mistake each. `tracesplit` reports ten problems in it.
- `fixed/` is the same services with each mistake corrected. `tracesplit -fail` stays quiet and exits 0.
- `testdata/cut/` is a module whose `main.go` was cut off partway, and `testdata/failed-build/` is one whose `main.go` holds the output of a failed `go build` instead of code. `tracesplit` refuses both with exit 3.

`shop` and `fixed` are real programs with their own `go.mod` and `go.sum`. `make replay` builds them, runs each scenario and compares trace IDs in the spans they write (see `tests/replay/`). The services, names and data are made up.
