// Package graph builds a module-level dependency graph from scanned files.
//
// A "module" here is a directory. An edge A -> B means "some file in A
// imports something that lives in B". Edge weight = number of such imports.
// Working at directory level keeps the graph small enough to read, and it
// treats Go packages, Python packages and JS folders the same way.
package graph

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Anki2004/codemap/internal/parser"
	"github.com/Anki2004/codemap/internal/scanner"
)

// Edge is a dependency from one directory to another.
type Edge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Weight int    `json:"weight"`
}

// Graph is the dependency graph of a repository.
type Graph struct {
	Nodes    []string       `json:"nodes"`
	Edges    []Edge         `json:"edges"`
	External map[string]int `json:"external"` // third-party package -> import count
}

// NodeScore ranks a module by how much the rest of the code depends on it.
type NodeScore struct {
	Name    string `json:"name"`
	FanIn   int    `json:"fanIn"`   // how many different modules import it
	Imports int    `json:"imports"` // total import statements pointing at it
}

// Count is a name with a number, used for external dependency rankings.
type Count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Build parses every supported file in files (paths relative to root) and
// returns the dependency graph. Files that cannot be read are skipped.
func Build(root string, files []scanner.FileInfo) *Graph {
	r := newResolver(root, files)

	weights := map[[2]string]int{}
	nodes := map[string]bool{}
	external := map[string]int{}

	for _, f := range files {
		p := parser.ForLanguage(f.Language)
		if p == nil {
			continue
		}
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		if err != nil {
			continue
		}
		imports, _ := p.Imports(f.Path, src) // partial results are still useful

		from := path.Dir(f.Path)
		nodes[from] = true

		for _, imp := range imports {
			target, ext := r.resolve(f, imp)
			switch {
			case ext != "":
				external[ext]++
			case target != "" && target != from:
				weights[[2]string{from, target}]++
				nodes[target] = true
			}
		}
	}

	g := &Graph{External: external}
	for n := range nodes {
		g.Nodes = append(g.Nodes, n)
	}
	sort.Strings(g.Nodes)

	for k, w := range weights {
		g.Edges = append(g.Edges, Edge{From: k[0], To: k[1], Weight: w})
	}
	sort.Slice(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		if a.From != b.From {
			return a.From < b.From
		}
		return a.To < b.To
	})
	return g
}

// MostImported returns the n modules with the highest fan-in. These are the
// "core" modules a newcomer should understand first. n <= 0 means all.
func (g *Graph) MostImported(n int) []NodeScore {
	fanIn := map[string]int{}
	imports := map[string]int{}
	for _, e := range g.Edges {
		fanIn[e.To]++
		imports[e.To] += e.Weight
	}

	scores := make([]NodeScore, 0, len(fanIn))
	for name, c := range fanIn {
		scores = append(scores, NodeScore{Name: name, FanIn: c, Imports: imports[name]})
	}
	sort.Slice(scores, func(i, j int) bool {
		a, b := scores[i], scores[j]
		if a.FanIn != b.FanIn {
			return a.FanIn > b.FanIn
		}
		if a.Imports != b.Imports {
			return a.Imports > b.Imports
		}
		return a.Name < b.Name
	})
	if n > 0 && len(scores) > n {
		scores = scores[:n]
	}
	return scores
}

// TopExternal returns the n most-imported third-party packages. n <= 0 means all.
func (g *Graph) TopExternal(n int) []Count {
	out := make([]Count, 0, len(g.External))
	for name, c := range g.External {
		out = append(out, Count{Name: name, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// DOT renders the graph in Graphviz format:
//
//	codemap graph --dot . | dot -Tpng -o graph.png
func (g *Graph) DOT() string {
	var sb strings.Builder
	sb.WriteString("digraph codemap {\n  rankdir=LR;\n  node [shape=box];\n")
	for _, e := range g.Edges {
		fmt.Fprintf(&sb, "  %q -> %q [label=%d];\n", e.From, e.To, e.Weight)
	}
	sb.WriteString("}\n")
	return sb.String()
}

// entryNames are file names that usually start a program.
var entryNames = map[string]bool{
	"main.go": true, "main.py": true, "__main__.py": true, "app.py": true,
	"manage.py": true, "wsgi.py": true, "asgi.py": true,
	"main.js": true, "main.ts": true, "app.js": true, "app.ts": true,
	"server.js": true, "server.ts": true,
}

// EntryPoints guesses where execution starts, using file-name conventions.
// It is a heuristic, not a guarantee.
func EntryPoints(files []scanner.FileInfo) []string {
	var out []string
	for _, f := range files {
		base := path.Base(f.Path)
		dir := path.Dir(f.Path)
		isIndex := strings.HasPrefix(base, "index.") && (dir == "." || path.Base(dir) == "src")
		if entryNames[base] || isIndex {
			out = append(out, f.Path)
		}
	}
	sort.Strings(out)
	return out
}

// ---- import resolution ----------------------------------------------------

// resolver maps an import specifier to a directory inside the repo.
type resolver struct {
	modPath string          // Go module path from go.mod ("" if none)
	dirs    map[string]bool // every directory that contains scanned files
	files   map[string]bool // every scanned file
}

func newResolver(root string, files []scanner.FileInfo) *resolver {
	r := &resolver{
		modPath: readModulePath(root),
		dirs:    map[string]bool{".": true},
		files:   map[string]bool{},
	}
	for _, f := range files {
		r.files[f.Path] = true
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			r.dirs[d] = true
		}
	}
	return r
}

// resolve returns either an in-repo target directory, or the name of an
// external package. Both are empty when the import is unresolvable or stdlib.
func (r *resolver) resolve(f scanner.FileInfo, imp string) (target, external string) {
	switch f.Language {
	case "Go":
		return r.resolveGo(imp)
	case "Python":
		return r.resolvePython(f, imp), ""
	case "JavaScript", "TypeScript":
		return r.resolveJS(f, imp)
	}
	return "", ""
}

func (r *resolver) resolveGo(imp string) (target, external string) {
	if r.modPath != "" && (imp == r.modPath || strings.HasPrefix(imp, r.modPath+"/")) {
		rel := strings.TrimPrefix(strings.TrimPrefix(imp, r.modPath), "/")
		if rel == "" {
			rel = "."
		}
		if r.dirs[rel] {
			return rel, ""
		}
		return "", ""
	}

	// Standard library paths have no dot in the first element ("fmt", "net/http").
	first, _, _ := strings.Cut(imp, "/")
	if !strings.Contains(first, ".") {
		return "", ""
	}
	// Third party: keep host/owner/repo (at most 3 segments).
	segs := strings.Split(imp, "/")
	if len(segs) > 3 {
		segs = segs[:3]
	}
	return "", strings.Join(segs, "/")
}

func (r *resolver) resolvePython(f scanner.FileInfo, imp string) string {
	// Relative import: leading dots count how many levels to go up.
	if strings.HasPrefix(imp, ".") {
		rest := strings.TrimLeft(imp, ".")
		dots := len(imp) - len(rest)
		base := path.Dir(f.Path)
		for i := 1; i < dots; i++ {
			base = path.Dir(base)
		}
		return r.pyLookup(base, rest)
	}

	// Absolute import: Python resolves these from a "source root" we do not
	// know, so try the importing file's directory and each ancestor in turn.
	for base := path.Dir(f.Path); ; base = path.Dir(base) {
		if t := r.pyLookup(base, imp); t != "" {
			return t
		}
		if base == "." {
			return ""
		}
	}
}

// pyLookup turns "a.b.c" under base into a directory: either a package
// directory base/a/b/c, or the directory holding the module base/a/b/c.py.
func (r *resolver) pyLookup(base, dotted string) string {
	p := path.Join(base, strings.ReplaceAll(dotted, ".", "/"))
	if r.dirs[p] {
		return p
	}
	if r.files[p+".py"] {
		return path.Dir(p)
	}
	return ""
}

var jsExts = []string{".ts", ".tsx", ".js", ".jsx"}

var nodeBuiltins = map[string]bool{
	"fs": true, "path": true, "os": true, "http": true, "https": true,
	"crypto": true, "util": true, "events": true, "stream": true, "url": true,
	"child_process": true, "assert": true, "buffer": true, "zlib": true,
}

func (r *resolver) resolveJS(f scanner.FileInfo, imp string) (target, external string) {
	if strings.HasPrefix(imp, ".") {
		return r.jsLookup(path.Dir(f.Path), imp), ""
	}

	// Bare specifier: an npm package (or a build-tool alias we cannot resolve).
	if strings.HasPrefix(imp, "node:") {
		return "", ""
	}
	segs := strings.Split(imp, "/")
	name := segs[0]
	switch {
	case name == "@" || strings.HasPrefix(name, "~") || strings.HasPrefix(name, "#"):
		return "", "" // alias like "@/components": skip
	case strings.HasPrefix(name, "@") && len(segs) > 1:
		name = segs[0] + "/" + segs[1] // scoped package: @scope/pkg
	}
	if nodeBuiltins[name] {
		return "", ""
	}
	return "", name
}

func (r *resolver) jsLookup(fromDir, spec string) string {
	p := path.Join(fromDir, spec)

	cands := []string{p}
	for _, ext := range jsExts {
		cands = append(cands, p+ext)
	}
	// TypeScript ESM style: import './x.js' really means ./x.ts
	if trimmed := strings.TrimSuffix(strings.TrimSuffix(p, ".js"), ".jsx"); trimmed != p {
		for _, ext := range jsExts {
			cands = append(cands, trimmed+ext)
		}
	}
	for _, c := range cands {
		if r.files[c] {
			return path.Dir(c)
		}
	}
	if r.dirs[p] { // import './ui' -> ./ui/index.js
		return p
	}
	return ""
}

// readModulePath returns the module path declared in root/go.mod, or "".
func readModulePath(root string) string {
	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		return ""
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}