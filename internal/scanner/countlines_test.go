package scanner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCountLines(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantLines int
	}{
		{"empty file", "", 0},
		{"single newline", "\n", 1},
		{"no trailing newline", "a", 1},
		{"trailing newline", "a\n", 1},
		{"two lines no trailing newline", "a\nb", 2},
		{"blank lines count", "a\n\nb\n", 3},
		{"windows line endings", "a\r\nb\r\n", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "f.txt")
			if err := os.WriteFile(p, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			lines, size, err := countLines(p)
			if err != nil {
				t.Fatal(err)
			}
			if lines != tt.wantLines {
				t.Errorf("lines = %d, want %d", lines, tt.wantLines)
			}
			if size != int64(len(tt.content)) {
				t.Errorf("size = %d, want %d", size, len(tt.content))
			}
		})
	}
}

// A file larger than the read buffer exercises the multi-chunk path.
func TestCountLinesLargeFile(t *testing.T) {
	const lines = 50000 // ~ 350 KB, several 64 KB chunks
	var content []byte
	for i := 0; i < lines; i++ {
		content = append(content, "some source line\n"...)
	}
	p := filepath.Join(t.TempDir(), "big.go")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatal(err)
	}
	got, size, err := countLines(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != lines || size != int64(len(content)) {
		t.Errorf("got %d lines / %d bytes, want %d / %d", got, size, lines, len(content))
	}
}

func TestCountLinesMissingFile(t *testing.T) {
	if _, _, err := countLines(filepath.Join(t.TempDir(), "nope.go")); err == nil {
		t.Error("expected an error for a missing file")
	}
}