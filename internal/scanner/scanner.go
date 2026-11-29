// Package scanner walks a repository and builds a summary of its files.
//
// Week 1 goal: a simple, sequential scanner with filtering.
// Week 3 goal: make it concurrent (see LEARNING.md).
package scanner

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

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

// Scan walks root and returns info about every recognised source file
// that passes the filters in opts.
func Scan(root string, opts Options) (*Result, error) {
	res := &Result{Root: root, ByLanguage: map[string]int{}}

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

		lang := DetectLanguage(d.Name())
		if lang == "" {
			return nil // skip unknown file types
		}
		if len(opts.Exts) > 0 && !opts.Exts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil // filtered out by --ext
		}

		lines, size, err := countLines(path)
		if err != nil {
			return nil // unreadable file: skip rather than abort the scan
		}

		res.Files = append(res.Files, FileInfo{
			Path:     rel,
			Language: lang,
			Lines:    lines,
			Size:     size,
		})
		res.TotalLines += lines
		res.ByLanguage[lang] += lines
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Biggest files first: these are often the most important (or most tangled).
	sort.Slice(res.Files, func(i, j int) bool {
		return res.Files[i].Lines > res.Files[j].Lines
	})
	return res, nil
}

func countLines(path string) (lines int, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	if st, err := f.Stat(); err == nil {
		size = st.Size()
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024) // allow long lines
	for sc.Scan() {
		lines++
	}
	return lines, size, sc.Err()
}
