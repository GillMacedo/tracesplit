package tests

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const skillPath = "../plugin/skills/finding-split-traces/SKILL.md"

// TestInstalledPlugin copies plugin/ to a directory outside this module, the
// way Claude Code installs it, and runs it with the command the skill uses.
// The plugin has no go.mod, so it must build from its .go files alone.
func TestInstalledPlugin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("run.sh is a POSIX shell script")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "tracesplit")
	err := filepath.WalkDir("../plugin", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("../plugin", p)
		target := filepath.Join(root, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	skill, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	const runLine = `sh "${CLAUDE_PLUGIN_ROOT}/scripts/run.sh" .`
	if !strings.Contains(string(skill), runLine) {
		t.Fatalf("SKILL.md doesn't contain the run line this test uses:\n%s", runLine)
	}
	shop, _ := filepath.Abs("../examples/shop")
	run := func(arg string) (int, string) {
		line := strings.TrimSuffix(runLine, ".") + arg
		cmd := exec.Command("sh", "-c", line)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CLAUDE_PLUGIN_ROOT="+root, "GOFLAGS=", "GOWORK=off", "TMPDIR="+dir)
		b, err := cmd.CombinedOutput()
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), string(b)
		} else if err != nil {
			t.Fatal(err)
		}
		return 0, string(b)
	}
	if code, out := run("-fail '" + shop + "'"); code != 1 || !strings.Contains(out, "10 problems.") {
		t.Fatalf("the installed plugin gave exit %d:\n%s", code, out)
	}
	// Exit 3 must come through run.sh unchanged.
	cut, _ := filepath.Abs("../examples/testdata/cut")
	if code, out := run("-fail '" + cut + "'"); code != 3 {
		t.Fatalf("run.sh on a cut-off file gave exit %d:\n%s", code, out)
	}
}

func TestManifests(t *testing.T) {
	var plugin struct{ Name, Version string }
	var market struct {
		Name    string
		Plugins []struct{ Name, Source string }
	}
	for p, v := range map[string]any{"../plugin/.claude-plugin/plugin.json": &plugin, "../.claude-plugin/marketplace.json": &market} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, v); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if plugin.Name != "tracesplit" || plugin.Version != "0.1.0" {
		t.Errorf("plugin.json: %+v", plugin)
	}
	if market.Name != "tracesplit-marketplace" || len(market.Plugins) != 1 || market.Plugins[0].Source != "./plugin" {
		t.Errorf("marketplace.json: %+v", market)
	}
	src, _ := os.ReadFile("../plugin/scripts/main.go")
	if !strings.Contains(string(src), `const version = "0.1.0"`) {
		t.Error("main.go version differs from plugin.json")
	}
	changelog, _ := os.ReadFile("../CHANGELOG.md")
	if !strings.Contains(string(changelog), "## [0.1.0]") {
		t.Error("CHANGELOG.md has no 0.1.0 section")
	}
}
