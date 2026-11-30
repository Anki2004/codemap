// Package testutil holds helpers shared by tests in several packages.
// It is only imported from _test.go files.
package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// RequireGit skips the test when git is not installed.
func RequireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

// Repo is a throwaway git repository in a temp directory.
type Repo struct {
	Dir string
	t   *testing.T
}

// NewRepo runs `git init` in a fresh temp directory.
func NewRepo(t *testing.T) *Repo {
	t.Helper()
	RequireGit(t)
	r := &Repo{Dir: t.TempDir(), t: t}
	r.run("git", "init", "-q")
	return r
}

// Commit writes files (path -> content), stages everything and commits as author.
// Each call must change at least one file, or git refuses to commit.
func (r *Repo) Commit(author string, files map[string]string) {
	r.t.Helper()
	for rel, content := range files {
		p := filepath.Join(r.Dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.run("git", "add", "-A")
	r.run("git",
		"-c", "user.name="+author,
		"-c", "user.email="+strings.ToLower(author)+"@example.com",
		"-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "change by "+author)
}

func (r *Repo) run(name string, args ...string) {
	r.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = r.Dir
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}