// Package scanner walks a repository and builds a summary of its files.
//
// Scanning has two phases:
//
//  1. collect: walk the directory tree and decide which files to look at
//     (cheap, sequential, no file contents are read).
//  2. count: open every selected file and count its lines
//     (the expensive part, run by a pool of worker goroutines).
package scanner

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/Anki2004/codemap/internal/gitignore"
)

// FileInfo describes a single source file.
type FileInfo struct {
	Path     string `json:"path"`     // path relative to the scan root
	Language string `json:"language"` // detected from the extension
	Lines    int    `json:"lines"`
	Size     int64  `json:"size"`
}

// Result is the output of a scan.
type Result struct {
	Root       string         `json:"root"`
	Files      []FileInfo     `json:"files"`
	TotalLines int            `json:"totalLines"`
	ByLanguage map[string]int `json:"byLanguage"` // language -> line count
}

// Options controls what Scan includes. The zero value means "everything".
type Options struct {
	// Exts restricts the scan to these extensions (lowercase, with a dot,
	// e.g. ".go"). A map[string]bool is Go's idiom for a set. Empty = all.
	Exts map[string]bool
	// Gitignore, if non-nil, excludes paths it matches.
	Gitignore *gitignore.Matcher
	// Workers is the number of goroutines that count lines in parallel.
	// 0 (the default) means one per CPU; 1 means no goroutines at all.
	Workers int
}

// ParseExts turns "go,py" or ".go, .py" into a set like {".go": true, ".py": true}.
func ParseExts(s string) map[string]bool {
	set := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "" {
			continue
		}
		if !strings.HasPrefix(part, ".") {
			part = "." + part
		}
		set[part] = true
	}
	return set
}

// ignoredDirs are directories that never contain useful source code.
var ignoredDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"vendor":       true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	"dist":         true,
	"build":        true,
	".idea":        true,
	".vscode":      true,
	"testdata":     true, // Go convention: fixtures, often a different module
}

// languages maps a file extension to a language name.
var languages = map[string]string{
	".go":   "Go",
	".py":   "Python",
	".js":   "JavaScript",
	".ts":   "TypeScript",
	".tsx":  "TypeScript",
	".jsx":  "JavaScript",
	".java": "Java",
	".rs":   "Rust",
	".c":    "C",
	".h":    "C",
	".cpp":  "C++",
	".rb":   "Ruby",
	".md":   "Markdown",
	".yaml": "YAML",
	".yml":  "YAML",
	".json": "JSON",
}

// DetectLanguage returns the language for a filename, or "" if unknown.
func DetectLanguage(name string) string {
	return languages[strings.ToLower(filepath.Ext(name))]
}

// candidate is a file selected by collect, waiting to have its lines counted.
type candidate struct {
	abs  string // path to open
	rel  string // slash-separated path relative to the root
	lang string
}

// Scan walks root and returns info about every recognised source file
// that passes the filters in opts.
//
// The result is identical for any value of opts.Workers: files are sorted by
// line count (largest first) and then by path, so the order in which workers
// finish never leaks into the output.
func Scan(root string, opts Options) (*Result, error) {
	cands, err := collect(root, opts)
	if err != nil {
		return nil, err
	}

	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if workers > len(cands) {
		workers = len(cands)
	}

	var infos []FileInfo
	switch {
	case len(cands) == 0:
		// nothing to do
	case workers <= 1:
		infos = countSequential(cands)
	default:
		infos = countConcurrent(cands, workers)
	}

	res := &Result{Root: root, Files: infos, ByLanguage: map[string]int{}}
	for _, f := range infos {
		res.TotalLines += f.Lines
		res.ByLanguage[f.Language] += f.Lines
	}

	// Biggest files first: these are often the most important (or most tangled).
	// Ties are broken by path so the order is fully deterministic.
	sort.Slice(res.Files, func(i, j int) bool {
		a, b := res.Files[i], res.Files[j]
		if a.Lines != b.Lines {
			return a.Lines > b.Lines
		}
		return a.Path < b.Path
	})
	return res, nil
}

// collect walks the tree and returns the files to count. It never reads file
// contents, so it is fast; the filters (.gitignore, --ext, ignored dirs) all
// run here.
func collect(root string, opts Options) ([]candidate, error) {
	var cands []candidate

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}

		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)

		// .gitignore rules apply to both files and directories.
		if opts.Gitignore.Match(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir // don't descend into ignored dirs
			}
			return nil
		}

		if d.IsDir() {
			if ignoredDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}

		// Only regular files: skip symlinks, sockets, devices. A symlink could
		// point outside the repo, and we must never read (or later serve) that.
		if !d.Type().IsRegular() {
			return nil
		}

		lang := DetectLanguage(d.Name())
		if lang == "" {
			return nil // skip unknown file types
		}
		if len(opts.Exts) > 0 && !opts.Exts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil // filtered out by --ext
		}

		cands = append(cands, candidate{abs: path, rel: rel, lang: lang})
		return nil
	})
	return cands, err
}

// count opens one candidate and measures it. ok is false for unreadable files.
func count(c candidate) (info FileInfo, ok bool) {
	lines, size, err := countLines(c.abs)
	if err != nil {
		return FileInfo{}, false // unreadable file: skip rather than abort the scan
	}
	return FileInfo{Path: c.rel, Language: c.lang, Lines: lines, Size: size}, true
}

// countSequential is the baseline: one file after another, no goroutines.
func countSequential(cands []candidate) []FileInfo {
	infos := make([]FileInfo, 0, len(cands))
	for _, c := range cands {
		if info, ok := count(c); ok {
			infos = append(infos, info)
		}
	}
	return infos
}

// countConcurrent is a worker pool (fan-out / fan-in):
//
//	feeder goroutine --jobs--> N workers --results--> collector (this goroutine)
//
// Rules that keep it correct:
//   - only the sender closes a channel: the feeder closes jobs, and a helper
//     goroutine closes results after every worker has finished (WaitGroup);
//   - only this goroutine appends to infos, so no mutex is needed.
func countConcurrent(cands []candidate, workers int) []FileInfo {
	jobs := make(chan candidate)
	results := make(chan FileInfo)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range jobs { // loop ends when jobs is closed and drained
				if info, ok := count(c); ok {
					results <- info
				}
			}
		}()
	}

	go func() { // feeder
		for _, c := range cands {
			jobs <- c
		}
		close(jobs)
	}()

	go func() { // closer: results must be closed or the loop below never ends
		wg.Wait()
		close(results)
	}()

	infos := make([]FileInfo, 0, len(cands))
	for info := range results {
		infos = append(infos, info)
	}
	return infos
}

// bufPool recycles read buffers between files and between workers.
// The first version of countLines used bufio.Scanner, which allocated a fresh
// 64 KB buffer per file: ~190 MB of garbage for 3000 files, and the benchmark
// showed workers=1 and workers=8 taking the same time (GC-bound). A pool of
// reusable buffers removes that cost. sync.Pool is safe for concurrent use.
var bufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 64*1024)
		return &b
	},
}

var newline = []byte{'\n'}

// countLines counts lines the same way bufio.Scanner did (a final line
// without a trailing newline still counts), but by counting '\n' bytes in
// large chunks. As a bonus there is no maximum line length any more.
func countLines(path string) (lines int, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	bp := bufPool.Get().(*[]byte)
	defer bufPool.Put(bp)
	buf := *bp

	var last byte
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			lines += bytes.Count(buf[:n], newline)
			last = buf[n-1]
			size += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return 0, 0, rerr
		}
	}
	if size > 0 && last != '\n' {
		lines++ // final line has no trailing newline
	}
	return lines, size, nil
}