package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// makeRepo writes a synthetic repo: files source files of lines lines each.
func makeRepo(b *testing.B, files, lines int) string {
	b.Helper()
	root := b.TempDir()
	body := strings.Repeat("some line of source code goes here\n", lines)
	for i := 0; i < files; i++ {
		p := filepath.Join(root, fmt.Sprintf("dir%d", i%50), fmt.Sprintf("file%d.go", i))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	return root
}

// BenchmarkCollect measures only the sequential directory walk (no file
// reads). Whatever time this takes cannot be sped up by adding workers to
// the counting phase (Amdahl's law), so compare it with BenchmarkScan.
func BenchmarkCollect(b *testing.B) {
	root := os.Getenv("CODEMAP_BENCH_DIR")
	if root == "" {
		root = makeRepo(b, 3000, 300)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := collect(root, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkScan compares worker counts.
//
//	go test ./internal/scanner -bench Scan -benchmem -run '^$'
//
// To benchmark a real repository instead of the synthetic one:
//
//	CODEMAP_BENCH_DIR=/path/to/repo go test ./internal/scanner -bench Scan -run '^$'
func BenchmarkScan(b *testing.B) {
	root := os.Getenv("CODEMAP_BENCH_DIR")
	if root == "" {
		root = makeRepo(b, 3000, 300)
	}

	for _, workers := range []int{1, 2, 4, 8, runtime.NumCPU()} {
		b.Run(fmt.Sprintf("workers=%d", workers), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := Scan(root, Options{Workers: workers}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}