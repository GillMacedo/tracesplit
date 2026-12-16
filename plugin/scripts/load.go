package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// untrusted is an input problem that makes any result meaningless. The tool
// prints these and exits 3 with no result.
type untrusted struct{ msgs []string }

func (u *untrusted) add(format string, args ...any) {
	u.msgs = append(u.msgs, fmt.Sprintf(format, args...))
}

type module struct {
	dir     string // as given on the command line, joined with the walk path
	path    string // the module path from go.mod
	buildIn string // a build-time instrumentation tool named in go.mod
}

type pkg struct {
	importPath string
	dir        string
	name       string
	files      []*file
	imports    []string // in-tree imports only
	buildIn    string   // build-time instrumentation of its module
}

type file struct {
	name    string // path for messages
	ast     *ast.File
	imports map[string]string // local name -> import path
}

type tree struct {
	fset     *token.FileSet
	modules  []module
	pkgs     map[string]*pkg // by import path
	nfiles   int
	only     []string // absolute roots; programs outside them aren't reported
	ctx      build.Context
	problems untrusted
}

// loadTree walks each root, finds Go modules and packages, and parses every
// non-test Go file that the build context includes.
func loadTree(roots []string, goos, goarch string, tags []string) *tree {
	t := &tree{fset: token.NewFileSet(), pkgs: map[string]*pkg{}}
	t.ctx = build.Default
	t.ctx.GOOS, t.ctx.GOARCH = goos, goarch
	t.ctx.CgoEnabled = true
	t.ctx.BuildTags = tags
	t.ctx.GOPATH = ""
	t.ctx.Dir = ""

	var dirs []string
	seen := map[string]bool{}
	walk := func(root string) {
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				t.problems.add("%s: %v", p, err)
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			base := d.Name()
			if p != root && (base == "vendor" || base == "testdata" || base == "node_modules" ||
				strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_")) {
				return filepath.SkipDir
			}
			abs := mustAbs(p)
			if seen[abs] {
				return filepath.SkipDir
			}
			seen[abs] = true
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				t.addModule(p, p)
			}
			dirs = append(dirs, p)
			return nil
		})
	}
	for _, root := range roots {
		st, err := os.Stat(root)
		if err != nil {
			t.problems.add("%s: %v", root, err)
			continue
		}
		if !st.IsDir() {
			t.problems.add("%s: not a directory. Pass the directory of a Go module or of a program inside one", root)
			continue
		}
		t.only = append(t.only, mustAbs(root))
		walk(root)
		// A root inside a module (cmd/api) imports packages elsewhere in
		// that module, so the whole module is read. Only programs under
		// the root are reported.
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
			if dir, ok := findGoModAbove(root); ok {
				walk(filepath.Clean(dir))
			}
		}
	}
	if len(t.problems.msgs) > 0 {
		return t
	}
	for _, d := range dirs {
		t.loadDir(d)
	}
	return t
}

func findGoModAbove(dir string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	rel := ""
	for {
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", false
		}
		rel = filepath.Join("..", rel)
		abs = parent
		if _, err := os.Stat(filepath.Join(abs, "go.mod")); err == nil {
			return filepath.Join(dir, rel), true
		}
	}
}

// addModule reads go.mod in dir. shown is the path to use in messages.
func (t *tree) addModule(dir, shown string) {
	for _, m := range t.modules {
		if filepath.Clean(m.dir) == filepath.Clean(shown) {
			return
		}
	}
	name := filepath.Join(shown, "go.mod")
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.problems.add("%s: %v", name, err)
		return
	}
	path, err := parseGoMod(data)
	if err != nil {
		t.problems.add("%s: %v", name, err)
		return
	}
	t.modules = append(t.modules, module{dir: shown, path: path, buildIn: buildTimeTool(data)})
}

var goModDirectives = map[string]bool{
	"module": true, "go": true, "toolchain": true, "require": true, "replace": true,
	"exclude": true, "retract": true, "godebug": true, "tool": true, "ignore": true,
}

// parseGoMod returns the module path. It also checks that every line has the
// form of a go.mod line, so a cut-off file, a merge conflict or pasted error
// output is refused rather than half read.
func parseGoMod(data []byte) (string, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return "", fmt.Errorf("empty go.mod")
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8Valid(data) {
		return "", fmt.Errorf("not a text file")
	}
	path := ""
	inBlock := false
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if j := strings.Index(line, "//"); j >= 0 {
			line = strings.TrimSpace(line[:j])
		}
		if line == "" {
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
			}
			continue
		}
		f := strings.Fields(line)
		if !goModDirectives[f[0]] {
			return "", fmt.Errorf("line %d: %q is not a go.mod directive; the file looks cut off, conflicted or replaced by other output", i+1, truncate(line, 60))
		}
		if strings.HasSuffix(line, "(") {
			inBlock = true
			continue
		}
		if f[0] == "module" {
			if len(f) != 2 {
				return "", fmt.Errorf("line %d: malformed module line", i+1)
			}
			p := f[1]
			if uq, err := strconv.Unquote(p); err == nil {
				p = uq
			}
			path = p
		}
	}
	if inBlock {
		return "", fmt.Errorf("a ( block is never closed; the file looks cut off")
	}
	if path == "" {
		return "", fmt.Errorf("no module line")
	}
	return path, nil
}

func utf8Valid(b []byte) bool { return strings.ToValidUTF8(string(b), "�") == string(b) }

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// moduleFor finds the innermost module that contains dir.
func (t *tree) moduleFor(dir string) (module, string, bool) {
	best := -1
	bestRel := ""
	absDir, _ := filepath.Abs(dir)
	for i, m := range t.modules {
		absMod, _ := filepath.Abs(m.dir)
		rel, err := filepath.Rel(absMod, absDir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if best < 0 || len(absMod) > len(mustAbs(t.modules[best].dir)) {
			best, bestRel = i, rel
		}
	}
	if best < 0 {
		return module{}, "", false
	}
	return t.modules[best], bestRel, true
}

func mustAbs(p string) string {
	a, _ := filepath.Abs(p)
	return a
}

func (t *tree) loadDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.problems.add("%s: %v", dir, err)
		return
	}
	var p *pkg
	names := map[string][]string{}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") ||
			strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
			continue
		}
		full := filepath.Join(dir, n)
		data, err := os.ReadFile(full)
		if err != nil {
			t.problems.add("%s: %v", full, err)
			continue
		}
		af, err := parser.ParseFile(t.fset, full, data, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.problems.add("%s: does not parse as Go (%s). A cut-off file, a merge conflict or saved error output gives no trustworthy result", full, firstLine(err.Error()))
			continue
		}
		ok, err := t.ctx.MatchFile(dir, n)
		if err != nil {
			t.problems.add("%s: %v", full, err)
			continue
		}
		if !ok {
			continue
		}
		if p == nil {
			mod, rel, found := t.moduleFor(dir)
			if !found {
				t.problems.add("%s: no go.mod in this directory or above it, so tracesplit can't tell import paths", dir)
				return
			}
			ip := mod.path
			if rel != "." {
				ip = mod.path + "/" + filepath.ToSlash(rel)
			}
			p = &pkg{importPath: ip, dir: dir, buildIn: mod.buildIn}
		}
		names[af.Name.Name] = append(names[af.Name.Name], n)
		f := &file{name: full, ast: af, imports: map[string]string{}}
		for _, is := range af.Imports {
			path, _ := strconv.Unquote(is.Path.Value)
			local := importName(path)
			if is.Name != nil {
				local = is.Name.Name
			}
			if local == "_" || local == "." {
				continue
			}
			f.imports[local] = path
		}
		p.files = append(p.files, f)
		t.nfiles++
	}
	if len(names) > 1 {
		var parts []string
		for n, fs := range names {
			parts = append(parts, fmt.Sprintf("%s (%s)", n, strings.Join(fs, ", ")))
		}
		sort.Strings(parts)
		t.problems.add("%s: files declare different packages: %s. go build fails here, so tracesplit gives no result", dir, strings.Join(parts, " and "))
		return
	}
	if p == nil {
		return
	}
	for n := range names {
		p.name = n
	}
	if old, dup := t.pkgs[p.importPath]; dup {
		t.problems.add("%s and %s: both have import path %s", old.dir, p.dir, p.importPath)
		return
	}
	t.pkgs[p.importPath] = p
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// link fills in each package's in-tree imports. An import of a package that
// belongs to a module in the tree but isn't there means go build would fail
// (a partial checkout, code not generated yet, or every file excluded by
// build constraints), so the tree is refused.
func (t *tree) link() {
	for _, p := range t.pkgs {
		seen := map[string]bool{}
		for _, f := range p.files {
			for _, path := range f.imports {
				if _, ok := t.pkgs[path]; ok {
					if !seen[path] {
						seen[path] = true
						p.imports = append(p.imports, path)
					}
					continue
				}
				if m, ok := t.ownerModule(path); ok {
					t.problems.add("%s imports %s, which belongs to module %s in this tree but has no Go files for %s/%s here. go build would fail, so tracesplit gives no result", f.name, path, m.path, t.ctx.GOOS, t.ctx.GOARCH)
				}
			}
		}
		sort.Strings(p.imports)
	}
}

// ownerModule returns the loaded module with the longest path that is a
// prefix of the import path.
func (t *tree) ownerModule(path string) (module, bool) {
	var best module
	found := false
	for _, m := range t.modules {
		if path == m.path || strings.HasPrefix(path, m.path+"/") {
			if !found || len(m.path) > len(best.path) {
				best, found = m, true
			}
		}
	}
	return best, found
}

// wanted reports whether a program's directory is under a requested root.
func (t *tree) wanted(dir string) bool {
	abs := mustAbs(dir)
	for _, r := range t.only {
		if abs == r || strings.HasPrefix(abs, r+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// reach returns the import paths of p and every in-tree package it imports,
// directly or not.
func (t *tree) reach(p *pkg) []string {
	seen := map[string]bool{}
	var out []string
	var visit func(string)
	visit = func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		out = append(out, path)
		for _, q := range t.pkgs[path].imports {
			visit(q)
		}
	}
	visit(p.importPath)
	sort.Strings(out)
	return out
}
