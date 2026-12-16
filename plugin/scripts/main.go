// Command tracesplit reads the Go source of services that use OpenTelemetry
// and reports the places where a trace breaks in two: no global propagator,
// HTTP and gRPC clients and servers without instrumentation, and requests
// built without the caller's context.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const version = "0.1.0"

// Exit codes are part of the interface.
const (
	exitOK        = 0
	exitFindings  = 1
	exitUsage     = 2
	exitUntrusted = 3
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type tagList []string

func (t *tagList) String() string { return strings.Join(*t, ",") }
func (t *tagList) Set(v string) error {
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			*t = append(*t, s)
		}
	}
	return nil
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tracesplit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fail := fs.Bool("fail", false, "exit 1 when there are findings")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	goos := fs.String("goos", "linux", "GOOS used to choose files by build constraints")
	goarch := fs.String("goarch", "amd64", "GOARCH used to choose files by build constraints")
	var tags tagList
	fs.Var(&tags, "tags", "extra build tags, comma-separated")
	showVersion := fs.Bool("version", false, "print the version")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: tracesplit [-fail] [-json] [-tags list] [-goos os] [-goarch arch] [DIR ...]\n\n")
		fmt.Fprintf(stderr, "Reads the Go source under each DIR (default .) and reports where OpenTelemetry\ntraces break between services.\n\nExit codes: 0 done, 1 findings with -fail, 2 bad usage, 3 input that can't be\ntrusted or nothing to check.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if *showVersion {
		fmt.Fprintln(stdout, "tracesplit", version)
		return exitOK
	}
	roots := fs.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, r := range roots {
		if strings.HasPrefix(r, "-") {
			fmt.Fprintf(stderr, "tracesplit: flags go before directories: %s\n", r)
			return exitUsage
		}
	}

	t := loadTree(roots, *goos, *goarch, tags)
	if len(t.problems.msgs) == 0 {
		t.link()
	}
	if len(t.problems.msgs) == 0 {
		if len(t.modules) == 0 {
			t.problems.add("%s: no go.mod found in or above it", strings.Join(roots, ", "))
		} else if len(t.pkgs) == 0 {
			t.problems.add("%s: no Go package found", strings.Join(roots, ", "))
		}
	}
	if len(t.problems.msgs) > 0 {
		fmt.Fprintln(stderr, "tracesplit: can't trust this input, so there is no result:")
		for _, m := range t.problems.msgs {
			fmt.Fprintln(stderr, "  "+m)
		}
		return exitUntrusted
	}
	r := analyze(t)
	traced, skipped := 0, 0
	for _, p := range r.Programs {
		if p.Traced {
			traced++
		}
		if p.Skipped {
			skipped++
		}
	}
	if traced == 0 {
		if skipped > 0 {
			fmt.Fprintf(stderr, "tracesplit: read %s. %s instrumented at build time (see go.mod), which tracesplit can't see in the source, and no other program uses OpenTelemetry. Nothing was checked.\n", counts(r), programsAre(skipped))
		} else if len(r.Programs) == 0 {
			fmt.Fprintf(stderr, "tracesplit: read %s, and none is a main package. tracesplit checks programs; pass the directory of a module that has one.\n", counts(r))
		} else {
			fmt.Fprintf(stderr, "tracesplit: read %s. None of the %d programs imports OpenTelemetry, so there is nothing to check.\n", counts(r), len(r.Programs))
		}
		return exitUntrusted
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if r.Findings == nil {
			r.Findings = []finding{}
		}
		enc.Encode(r)
	} else {
		printText(stdout, r, traced, skipped)
	}
	if *fail && len(r.Findings) > 0 {
		return exitFindings
	}
	return exitOK
}

func counts(r *report) string {
	return fmt.Sprintf("%s, %s and %s", plural(r.Modules, "module"), plural(r.Packages, "package"), plural(r.Files, "file"))
}

func programsAre(n int) string {
	if n == 1 {
		return "1 program is"
	}
	return fmt.Sprintf("%d programs are", n)
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func printText(w io.Writer, r *report, traced, skipped int) {
	head := fmt.Sprintf("tracesplit: read %s. %s use OpenTelemetry.", counts(r), plural(traced, "program"))
	if traced == 1 {
		head = fmt.Sprintf("tracesplit: read %s. 1 program uses OpenTelemetry.", counts(r))
	}
	if skipped > 0 {
		head += fmt.Sprintf(" %s instrumented at build time and not checked.", programsAre(skipped))
	}
	if len(r.Findings) == 0 {
		head += " No place found where a trace breaks."
	} else {
		head += fmt.Sprintf(" %s.", plural(len(r.Findings), "problem"))
	}
	fmt.Fprintln(w, wrap(head, 80, ""))
	fmt.Fprintln(w)
	for _, p := range r.Programs {
		if !p.Traced {
			fmt.Fprintln(w, wrap(fmt.Sprintf("%s: %s", p.Program, p.Setup), 80, "  "))
			continue
		}
		line := fmt.Sprintf("%s: %s", p.Program, p.Setup)
		if len(p.Propagator) > 0 {
			line += "; propagator: " + strings.Join(p.Propagator, ", ")
		}
		fmt.Fprintln(w, wrap(line, 80, "  "))
	}
	for _, f := range r.Findings {
		fmt.Fprintln(w)
		fmt.Fprintf(w, "%s  %s:%d\n", f.Code, f.File, f.Line)
		if len(f.Programs) > 1 {
			fmt.Fprintln(w, wrap("in "+strings.Join(f.Programs, ", "), 80, "  "))
		}
		fmt.Fprintln(w, wrap(f.Message, 80, "  "))
	}
}

// wrap breaks text at spaces so no line passes width, indenting each line.
func wrap(text string, width int, indent string) string {
	var lines []string
	line := indent
	for _, word := range strings.Fields(text) {
		if line != indent && len(line)+1+len(word) > width {
			lines = append(lines, line)
			line = indent
		}
		if line != indent {
			line += " "
		}
		line += word
	}
	if line != indent {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
