package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A tree tracesplit can't trust must never give a result: exit 3 with and
// without -fail and with -json, and nothing on stdout.
func expectRefused(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{dir}, {"-fail", dir}, {"-json", dir}, {"-json", "-fail", dir}} {
		res := runTool(t, args...)
		if res.code != 3 {
			t.Errorf("%v: exit %d, want 3\n%s%s", args, res.code, res.stdout, res.stderr)
		}
		if res.stdout != "" {
			t.Errorf("%v: printed a result:\n%s", args, res.stdout)
		}
		if !strings.Contains(res.stderr, "tracesplit:") {
			t.Errorf("%v: no reason on stderr", args)
		}
	}
}

func TestExampleInputsRefused(t *testing.T) {
	expectRefused(t, "examples/testdata/cut")
	expectRefused(t, "examples/testdata/failed-build")
}

// copyFixed copies examples/fixed so one file can be damaged.
func copyFixed(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "fixed")
	err := filepath.Walk("../examples/fixed", func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("../examples/fixed", p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// TestDamagedRealProgram damages one file at a time in a program that is
// otherwise clean. Every version must be refused, never reported clean.
func TestDamagedRealProgram(t *testing.T) {
	main := filepath.Join("cmd", "storefront", "main.go")
	tel := filepath.Join("internal", "telemetry", "telemetry.go")
	damage := map[string]func(string) []byte{
		"empty main.go":       func(string) []byte { return nil },
		"garbage main.go":     func(string) []byte { return []byte("\x7fELF\x02\x01\x01\x00garbage") },
		"main.go cut in half": func(s string) []byte { return []byte(s[:len(s)/2]) },
		"main.go is build output": func(string) []byte {
			return []byte("# example.com/fixed/cmd/storefront\ncmd/storefront/main.go:30:2: undefined: grpc\n")
		},
		"main.go with conflict": func(s string) []byte {
			return []byte(strings.Replace(s, "func main() {", "<<<<<<< HEAD\nfunc main() {\n=======\nfunc main() {\n>>>>>>> fix\n", 1))
		},
	}
	for name, f := range damage {
		t.Run(name, func(t *testing.T) {
			dir := copyFixed(t)
			p := filepath.Join(dir, main)
			orig, _ := os.ReadFile(p)
			os.WriteFile(p, f(string(orig)), 0o644)
			expectRefused(t, dir)
		})
	}
	t.Run("shared telemetry package missing", func(t *testing.T) {
		dir := copyFixed(t)
		os.Remove(filepath.Join(dir, tel))
		expectRefused(t, dir)
	})
	t.Run("telemetry package cut off", func(t *testing.T) {
		dir := copyFixed(t)
		p := filepath.Join(dir, tel)
		orig, _ := os.ReadFile(p)
		os.WriteFile(p, orig[:len(orig)-40], 0o644)
		expectRefused(t, dir)
	})
	for name, body := range map[string]string{
		"empty go.mod":       "",
		"garbage go.mod":     "\x00\x01garbage",
		"go.mod cut off":     "module example.com/fixed\n\ngo 1.26.0\n\nrequire (\n\tgo.opentelemetry.io/otel v1.48.0\n",
		"go.mod is an error": "go: example.com/fixed: malformed module path\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := copyFixed(t)
			os.WriteFile(filepath.Join(dir, "go.mod"), []byte(body), 0o644)
			expectRefused(t, dir)
		})
	}
	t.Run("only one program asked, damage elsewhere in the module", func(t *testing.T) {
		dir := copyFixed(t)
		os.WriteFile(filepath.Join(dir, tel), []byte("package telemetry\n\nfunc Setup( {\n"), 0o644)
		expectRefused(t, filepath.Join(dir, "cmd", "inventory"))
	})
	t.Run("undamaged copy is clean", func(t *testing.T) {
		dir := copyFixed(t)
		if res := runTool(t, "-fail", dir); res.code != 0 {
			t.Errorf("exit %d: %s%s", res.code, res.stdout, res.stderr)
		}
	})
}
