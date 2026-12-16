// Command replay builds the example programs and runs them, to show that
// each problem tracesplit reports in examples/shop really splits a trace and
// that examples/fixed keeps every trace whole.
//
// Each scenario starts the storefront and one downstream program, sends one
// request to the storefront, and compares trace IDs: the storefront's server
// span against every span the downstream program wrote. Spans are written by
// the OpenTelemetry stdout exporter, one file per process.
//
// Run it from the repository root with "make replay". It needs the Go module
// cache or network access to build the examples.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type scenario struct {
	finding    string // what tracesplit reports, or "" for the control runs
	storefront string // shop or fixed
	down       string // downstream program
	downSet    string // shop or fixed
	path       string // storefront path to request
	split      bool   // expected result
}

var programs = []string{"storefront", "inventory", "billing", "shipping", "ledger", "search", "reviews"}

func main() {
	root, _ := os.Getwd()
	work, err := os.MkdirTemp("", "tracesplit-replay")
	check(err)
	defer os.RemoveAll(work)

	for _, set := range []string{"shop", "fixed"} {
		for _, p := range programs {
			cmd := exec.Command("go", "build", "-o", filepath.Join(work, set+"-"+p), "./cmd/"+p)
			cmd.Dir = filepath.Join(root, "examples", set)
			cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
			if out, err := cmd.CombinedOutput(); err != nil {
				fmt.Fprintf(os.Stderr, "building %s/%s: %v\n%s", set, p, err, out)
				os.Exit(1)
			}
		}
	}

	scenarios := []scenario{
		{"PLAIN-CLIENT (http.Get)", "shop", "inventory", "fixed", "/product", true},
		{"PLAIN-CLIENT (client without otelhttp)", "shop", "inventory", "fixed", "/cart", true},
		{"NO-CONTEXT (http.NewRequest)", "shop", "billing", "fixed", "/checkout", true},
		{"PLAIN-GRPC-CLIENT", "shop", "ledger", "fixed", "/balance", true},
		{"PLAIN-ROUTE", "fixed", "inventory", "shop", "/reserve", true},
		{"NO-PROPAGATOR", "fixed", "billing", "shop", "/checkout", true},
		{"PLAIN-SERVER", "fixed", "shipping", "shop", "/ship", true},
		{"PLAIN-GRPC-SERVER", "fixed", "ledger", "shop", "/balance", true},
		{"MISMATCH (b3 only)", "fixed", "search", "shop", "/search", true},
		{"NO-TRACE-FORMAT (baggage only)", "fixed", "reviews", "shop", "/reviews", true},
	}
	for _, path := range []string{"/product", "/cart", "/checkout", "/balance", "/reserve", "/ship", "/search", "/reviews"} {
		down := map[string]string{"/product": "inventory", "/cart": "inventory", "/checkout": "billing", "/balance": "ledger",
			"/reserve": "inventory", "/ship": "shipping", "/search": "search", "/reviews": "reviews"}[path]
		scenarios = append(scenarios, scenario{"", "fixed", down, "fixed", path, false})
	}

	fmt.Println("storefront  downstream       request    expected  result")
	failed := 0
	for i, sc := range scenarios {
		split, detail, err := runScenario(work, i, sc)
		res := "whole"
		if split {
			res = "split"
		}
		if err != nil {
			res = "error: " + err.Error()
		}
		want := "whole"
		if sc.split {
			want = "split"
		}
		mark := ""
		if err != nil || split != sc.split {
			failed++
			mark = "  <-- unexpected"
		}
		label := sc.finding
		if label == "" {
			label = "control"
		}
		fmt.Printf("%-10s  %-15s  %-9s  %-8s  %s%s\n    %s: %s\n", sc.storefront, sc.downSet+"/"+sc.down, sc.path, want, res, mark, label, detail)
	}
	if failed > 0 {
		fmt.Printf("%d scenarios did not behave as expected\n", failed)
		os.Exit(1)
	}
	fmt.Printf("all %d scenarios behaved as expected\n", len(scenarios))
}

func runScenario(work string, i int, sc scenario) (bool, string, error) {
	dir := filepath.Join(work, fmt.Sprint(i))
	check(os.MkdirAll(dir, 0o755))
	downAddr, frontAddr := freeAddr(), freeAddr()
	env := []string{
		"INVENTORY_URL=http://" + downAddr, "BILLING_URL=http://" + downAddr, "SHIPPING_URL=http://" + downAddr,
		"SEARCH_URL=http://" + downAddr, "REVIEWS_URL=http://" + downAddr, "LEDGER_ADDR=" + downAddr,
	}
	downFile, frontFile := filepath.Join(dir, "down.json"), filepath.Join(dir, "front.json")
	down := start(filepath.Join(work, sc.downSet+"-"+sc.down), downAddr, downFile, nil)
	defer stop(down)
	front := start(filepath.Join(work, sc.storefront+"-storefront"), frontAddr, frontFile, env)
	defer stop(front)
	if err := waitListening(downAddr); err != nil {
		return false, "", err
	}
	if err := waitListening(frontAddr); err != nil {
		return false, "", err
	}
	resp, err := http.Get("http://" + frontAddr + sc.path)
	if err != nil {
		return false, "", err
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return false, "", fmt.Errorf("storefront answered %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	// The exporter writes each span synchronously when it ends. The
	// downstream span ends before the response reaches the storefront, and
	// the storefront's server span ends right after it replies.
	time.Sleep(300 * time.Millisecond)

	frontSpans, err := readSpans(frontFile)
	if err != nil {
		return false, "", err
	}
	downSpans, err := readSpans(downFile)
	if err != nil {
		return false, "", err
	}
	var rootTrace string
	for _, s := range frontSpans {
		if !s.Parent.valid() {
			rootTrace = s.SpanContext.TraceID
		}
	}
	if rootTrace == "" {
		return false, "", errors.New("the storefront wrote no server span")
	}
	if len(downSpans) == 0 {
		return false, "", errors.New("the downstream program wrote no span")
	}
	traces := map[string]bool{rootTrace: true}
	other := 0
	for _, s := range downSpans {
		traces[s.SpanContext.TraceID] = true
		if s.SpanContext.TraceID != rootTrace {
			other++
		}
	}
	detail := fmt.Sprintf("%d storefront spans, %d %s spans, %d of them outside the storefront's trace, %d trace IDs in all",
		len(frontSpans), len(downSpans), sc.down, other, len(traces))
	return other > 0, detail, nil
}

type spanContext struct {
	TraceID string
	SpanID  string
}

func (s spanContext) valid() bool { return s.TraceID != "" && strings.Trim(s.TraceID, "0") != "" }

type span struct {
	Name        string
	SpanContext spanContext
	Parent      spanContext
}

func readSpans(name string) ([]span, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []span
	dec := json.NewDecoder(f)
	for {
		var s span
		if err := dec.Decode(&s); err == io.EOF {
			return out, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		out = append(out, s)
	}
}

func start(bin, addr, traceFile string, env []string) *exec.Cmd {
	cmd := exec.Command(bin)
	cmd.Env = append(append(os.Environ(), "ADDR="+addr, "TRACE_FILE="+traceFile), env...)
	cmd.Stderr = io.Discard
	check(cmd.Start())
	return cmd
}

func stop(cmd *exec.Cmd) {
	cmd.Process.Kill()
	cmd.Wait()
}

func freeAddr() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	check(err)
	defer l.Close()
	return l.Addr().String()
}

func waitListening(addr string) error {
	for i := 0; i < 100; i++ {
		c, err := net.Dial("tcp", addr)
		if err == nil {
			c.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("nothing listens on %s", addr)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
