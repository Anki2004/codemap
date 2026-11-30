package scanner

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The concurrent scanner must return exactly what the sequential one does,
// no matter how many workers run or in which order they finish.
// Run with: go test -race ./internal/scanner
func TestScanConcurrentMatchesSequential(t *testing.T) {
	root := t.TempDir()
	exts := []string{".go", ".py", ".js"}
	for i := 0; i < 300; i++ {
		rel := fmt.Sprintf("pkg%d/file%d%s", i%17, i, exts[i%3])
		// i%40+1 lines: lots of files share a line count, so ties must be
		// broken deterministically (by path) for the results to be equal.
		write(t, root, rel, strings.Repeat("x\n", i%40+1))
	}

	seq, err := Scan(root, Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(seq.Files) != 300 {
		t.Fatalf("sequential scan found %d files, want 300", len(seq.Files))
	}

	for _, workers := range []int{2, 8, 0} { // 0 = all CPUs
		got, err := Scan(root, Options{Workers: workers})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(seq, got) {
			t.Errorf("workers=%d: result differs from sequential scan", workers)
		}
	}
}

func TestScanEmptyDir(t *testing.T) {
	for _, workers := range []int{1, 4} {
		res, err := Scan(t.TempDir(), Options{Workers: workers})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Files) != 0 || res.TotalLines != 0 {
			t.Errorf("workers=%d: expected an empty result, got %+v", workers, res)
		}
	}
}