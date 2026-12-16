package tests

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

type jsonReport struct {
	Programs []struct {
		Program string
		Traced  bool
		Skipped bool
	}
	Findings []struct {
		Code     string
		File     string
		Line     int
		Programs []string
	}
}

func decode(t *testing.T, s string) jsonReport {
	t.Helper()
	var r jsonReport
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, s)
	}
	return r
}

func findingList(r jsonReport) []string {
	var out []string
	for _, f := range r.Findings {
		out = append(out, f.Code+" "+f.File+":"+itoa(f.Line))
	}
	sort.Strings(out)
	return out
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// TestShop checks every planted mistake, at its line. tests/replay shows
// each of them splitting a real trace.
func TestShop(t *testing.T) {
	res := runTool(t, "-json", "examples/shop")
	if res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	want := []string{
		"MISMATCH examples/shop/cmd/search/main.go:24",
		"NO-CONTEXT examples/shop/cmd/storefront/main.go:46",
		"NO-PROPAGATOR examples/shop/cmd/billing/main.go:21",
		"NO-TRACE-FORMAT examples/shop/cmd/reviews/main.go:23",
		"PLAIN-CLIENT examples/shop/cmd/storefront/main.go:27",
		"PLAIN-CLIENT examples/shop/cmd/storefront/main.go:37",
		"PLAIN-GRPC-CLIENT examples/shop/cmd/storefront/main.go:29",
		"PLAIN-GRPC-SERVER examples/shop/cmd/ledger/main.go:36",
		"PLAIN-ROUTE examples/shop/cmd/inventory/main.go:23",
		"PLAIN-SERVER examples/shop/cmd/shipping/main.go:22",
	}
	sort.Strings(want)
	if got := findingList(decode(t, res.stdout)); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if res := runTool(t, "-fail", "examples/shop"); res.code != 1 {
		t.Errorf("-fail on shop: exit %d", res.code)
	}
}

func TestFixedIsQuiet(t *testing.T) {
	res := runTool(t, "-fail", "-json", "examples/fixed")
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	r := decode(t, res.stdout)
	if len(r.Findings) != 0 || len(r.Programs) != 7 {
		t.Errorf("findings %v, %d programs", findingList(r), len(r.Programs))
	}
}

// TestOneProgram reads a single program inside the shop module. The shared
// telemetry package outside it must still be read.
func TestOneProgram(t *testing.T) {
	res := runTool(t, "-json", "examples/shop/cmd/storefront")
	if res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	r := decode(t, res.stdout)
	if len(r.Programs) != 1 || len(r.Findings) != 4 {
		t.Errorf("programs %+v, findings %v", r.Programs, findingList(r))
	}
}
