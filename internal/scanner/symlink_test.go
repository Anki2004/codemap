package scanner

import (
	"os"
	"path/filepath"
	"testing"
)

// A symlink inside the repo pointing at a file outside it must not be scanned:
// the HTTP server would otherwise serve the outside file's contents.
func TestScanSkipsSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, outside, "secret.go", "package secret\n")
	write(t, root, "real.go", "package real\n")

	if err := os.Symlink(filepath.Join(outside, "secret.go"), filepath.Join(root, "link.go")); err != nil {
		t.Skipf("cannot create symlinks here (common on Windows without privileges): %v", err)
	}

	res, err := Scan(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files) != 1 || res.Files[0].Path != "real.go" {
		t.Errorf("expected only real.go, got %+v", res.Files)
	}
}