.PHONY: test lint demo replay

test:
	test -z "$$(gofmt -l plugin tests)"
	go vet ./...
	go test -race -count=1 ./...

lint:
	claude plugin validate ./plugin --strict
	claude plugin validate . --strict

# shop has findings, so -fail exits 1 there. fixed must stay quiet under
# -fail. A cut-off file and saved build output must be refused with exit 3.
demo:
	go run ./plugin/scripts examples/shop
	sh plugin/scripts/run.sh -fail examples/shop > /dev/null || test $$? -eq 1
	sh plugin/scripts/run.sh -fail examples/fixed
	sh plugin/scripts/run.sh -fail examples/testdata/cut 2> /dev/null || test $$? -eq 3
	sh plugin/scripts/run.sh -fail examples/testdata/failed-build 2> /dev/null || test $$? -eq 3

# Builds the example services (needs the module cache or network), runs
# them and compares trace IDs. See tests/replay/main.go.
replay:
	cd tests/replay && GOFLAGS= go build -o "$${TMPDIR:-/tmp}/tracesplit-replay" .
	"$${TMPDIR:-/tmp}/tracesplit-replay" | tee tests/replay/output.txt
