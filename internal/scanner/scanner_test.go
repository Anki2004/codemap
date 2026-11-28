package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anki2004/codemap/internal/gitignore"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fixture builds a small fake repo and returns its root.
func fixture(t *testing.T) string {
	root := t.TempDir()
	write(t, root, "main.go", "package main\n\nfunc main() {}\n") // 3 lines
	write(t, root, "pkg/util.py", "a = 1\nb = 2\n")               // 2 lines
	write(t, root, "node_modules/lib/x.js", "ignored\n")          // always skipped
	write(t, root, "README.txt", "unknown type\n")                // unknown type
	write(t, root, "gen/out.go", "package gen\n")                 // 1 line
	return root
}

func TestDetectLanguage(t *testing.T) {
	cases := map[string]string{
		"main.go":   "Go",
		"app.PY":    "Python",
		"index.tsx": "TypeScript",
		"notes.txt": "",
		"Makefile":  "",
	}
	for name, want := range cases {
		if got := DetectLanguage(name); got != want {
			t.Errorf("DetectLanguage(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestParseExts(t *testing.T) {
	got := ParseExts("go, .PY,,ts")
	for _, want := range []string{".go", ".py", ".ts"} {
		if !got[want] {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("got %d entries, want 3: %v", len(got), got)
	}
}

func TestScan(t *testing.T) {
	root := fixture(t)

	res, err := Scan(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 3 {
		t.Fatalf("got %d files, want 3: %+v", len(res.Files), res.Files)
	}
	if res.TotalLines != 6 {
		t.Errorf("TotalLines = %d, want 6", res.TotalLines)
	}
	if res.ByLanguage["Go"] != 4 || res.ByLanguage["Python"] != 2 {
		t.Errorf("unexpected ByLanguage: %v", res.ByLanguage)
	}
	if res.Files[0].Path != "main.go" { // sorted by lines, descending
		t.Errorf("expected main.go first, got %s", res.Files[0].Path)
	}
}

func TestScanExtFilter(t *testing.T) {
	root := fixture(t)

	res, err := Scan(root, Options{Exts: ParseExts("py")})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 1 || res.Files[0].Path != "pkg/util.py" {
		t.Errorf("expected only pkg/util.py, got %+v", res.Files)
	}
}

func TestScanGitignore(t *testing.T) {
	root := fixture(t)
	m := gitignore.Parse(strings.NewReader("gen/\n*.py\n"))

	res, err := Scan(root, Options{Gitignore: m})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 1 || res.Files[0].Path != "main.go" {
		t.Errorf("expected only main.go, got %+v", res.Files)
	}
}
