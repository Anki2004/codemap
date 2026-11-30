package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Anki2004/codemap/internal/testutil"
)

func TestBuildWithoutGit(t *testing.T) {
	testutil.RequireGit(t) // so "not a repo" is the reason git info is missing
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := Build(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if m.GitAvailable || m.GitError == "" {
		t.Errorf("expected git to be unavailable with an error message, got %+v", m)
	}
	if len(m.Files) != 1 {
		t.Errorf("got %d files, want 1", len(m.Files))
	}
	// Lists must be empty, not nil, so they serialise as [] in JSON.
	if m.Hotspots == nil || m.Contributors == nil || m.EntryPoints == nil {
		t.Error("slices should be non-nil")
	}
}

func TestBuildWithGit(t *testing.T) {
	repo := testutil.NewRepo(t)
	repo.Commit("Alice", map[string]string{
		"main.go": "package main\n",
		"util.go": "package main\n",
	})
	repo.Commit("Bob", map[string]string{
		"main.go": "package main\n\nfunc main() {}\n",
	})

	m, err := Build(repo.Dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !m.GitAvailable || m.Commits != 2 {
		t.Fatalf("GitAvailable=%v Commits=%d (err %q)", m.GitAvailable, m.Commits, m.GitError)
	}
	if len(m.Hotspots) == 0 || m.Hotspots[0].Path != "main.go" {
		t.Errorf("hotspots = %+v, want main.go first", m.Hotspots)
	}
	if len(m.Contributors) != 2 {
		t.Errorf("contributors = %+v", m.Contributors)
	}

	if _, ok := m.File("main.go"); !ok {
		t.Error("File(main.go) not found")
	}
	if _, ok := m.File("../etc/passwd"); ok {
		t.Error("File must only find scanned files")
	}
}