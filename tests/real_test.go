package tests

import (
	"strings"
	"testing"
)

// Real service code copied from two public demo repositories. See
// tests/testdata/real/README.md for sources, commits and licenses.

// TestRealFrontend: the Online Boutique frontend posts to the shopping
// assistant with http.NewRequest and http.DefaultClient from a handler, so
// that call carries no trace context. Its metadata client also has no
// otelhttp transport.
func TestRealFrontend(t *testing.T) {
	res := runTool(t, "-json", "tests/testdata/real/gcp-frontend")
	if res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	got := strings.Join(findingList(decode(t, res.stdout)), "\n")
	want := strings.Join([]string{
		"NO-CONTEXT tests/testdata/real/gcp-frontend/handlers.go:465",
		"PLAIN-CLIENT tests/testdata/real/gcp-frontend/deployment_details.go:38",
		"PLAIN-CLIENT tests/testdata/real/gcp-frontend/handlers.go:472",
	}, "\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Correctly instrumented services must stay quiet under -fail.
func TestRealHealthy(t *testing.T) {
	for _, dir := range []string{"tests/testdata/real/gcp-checkoutservice", "tests/testdata/real/oteldemo-product-catalog"} {
		res := runTool(t, "-fail", dir)
		if res.code != 0 || !strings.Contains(res.stdout, "No place found where a trace breaks.") {
			t.Errorf("%s: exit %d\n%s%s", dir, res.code, res.stdout, res.stderr)
		}
	}
}

// The OpenTelemetry demo's checkout is instrumented by otelc at build time.
// Its source has no otelgrpc, so tracesplit must not report it, and must not
// call it clean either.
func TestRealBuildTimeInstrumentation(t *testing.T) {
	expectRefused(t, "tests/testdata/real/oteldemo-checkout")
}
