package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anki2004/codemap/internal/model"
	"github.com/Anki2004/codemap/internal/testutil"
)

// project writes a small multi-language project and returns its root.
func project(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"main.go":        "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println() }\n",
		"util/util.go":   "package util\n",
		"app.py":         "import os\n",
		"README.txt":     "not a scanned file type\n",
		"node_modules/x": "ignored\n",
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func newServer(root, token string) *Server {
	s := New(root, model.Options{}, token)
	s.Logf = func(string, ...any) {} // keep test output quiet
	return s
}

func get(h http.Handler, target string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealth(t *testing.T) {
	rec := get(newServer(project(t), "").Handler(), "/api/health")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestMap(t *testing.T) {
	rec := get(newServer(project(t), "").Handler(), "/api/map")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got struct {
		Files []struct{ Path string } `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	// main.go, util/util.go, app.py (README.txt is unknown, node_modules ignored)
	if len(got.Files) != 3 {
		t.Errorf("got %d files, want 3: %+v", len(got.Files), got.Files)
	}
}

func TestFile(t *testing.T) {
	rec := get(newServer(project(t), "").Handler(), "/api/file?path=main.go")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got struct {
		Path    string   `json:"path"`
		Content string   `json:"content"`
		Lines   int      `json:"lines"`
		Imports []string `json:"imports"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Path != "main.go" || !strings.Contains(got.Content, "func main()") || got.Lines != 5 {
		t.Errorf("unexpected response: %+v", got)
	}
	if len(got.Imports) != 1 || got.Imports[0] != "fmt" {
		t.Errorf("imports = %v, want [fmt]", got.Imports)
	}
}

// SECURITY: nothing outside the scanned set may ever be served.
func TestFileRejectsEverythingOutsideTheScannedSet(t *testing.T) {
	root := project(t)

	// A real, readable Go file that lives OUTSIDE the project root.
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.go")
	if err := os.WriteFile(secret, []byte("package secret // TOP SECRET\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, secret) // e.g. ../TestX123/001/secret.go
	if err != nil {
		t.Skip("cannot build a relative path to the outside file")
	}

	h := newServer(root, "").Handler()
	paths := []string{
		rel,                        // traversal to a real file
		"../../etc/passwd",         // classic traversal
		`..\..\windows\win.ini`,    // Windows-style traversal
		"/etc/passwd",              // absolute path
		secret,                     // absolute path to the outside file
		"README.txt",               // exists inside root, but is not a scanned type
		"node_modules/x",           // exists inside root, but is ignored
		"nope.go",                  // does not exist
		"util/../../../etc/passwd", // traversal hidden behind a real folder
	}
	for _, p := range paths {
		rec := get(h, "/api/file?path="+url.QueryEscape(p))
		if rec.Code != http.StatusNotFound {
			t.Errorf("path %q: status %d, want 404", p, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "TOP SECRET") {
			t.Errorf("path %q leaked file contents", p)
		}
	}

	if rec := get(h, "/api/file"); rec.Code != http.StatusBadRequest {
		t.Errorf("missing path: status %d, want 400", rec.Code)
	}
}

func TestAuthToken(t *testing.T) {
	h := newServer(project(t), "s3cret").Handler()

	if rec := get(h, "/api/map"); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: status %d, want 401", rec.Code)
	}
	if rec := get(h, "/api/map", "Authorization", "Bearer wrong"); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong token: status %d, want 401", rec.Code)
	}
	if rec := get(h, "/api/map", "Authorization", "Bearer s3cret"); rec.Code != http.StatusOK {
		t.Errorf("right token: status %d, want 200", rec.Code)
	}
	if rec := get(h, "/api/health"); rec.Code != http.StatusOK {
		t.Errorf("health must not need a token, got %d", rec.Code)
	}
}

func TestContributorsNeedGit(t *testing.T) {
	testutil.RequireGit(t)
	rec := get(newServer(project(t), "").Handler(), "/api/contributors")
	if rec.Code != http.StatusNotFound {
		t.Errorf("non-repo: status %d, want 404", rec.Code)
	}
}

func TestContributorsAndGitInFile(t *testing.T) {
	repo := testutil.NewRepo(t)
	repo.Commit("Alice", map[string]string{"pkg/a.go": "package pkg\n", "main.go": "package main\n"})
	repo.Commit("Bob", map[string]string{"main.go": "package main\n\nfunc main() {}\n"})

	h := newServer(repo.Dir, "").Handler()

	rec := get(h, "/api/contributors?path=pkg")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var people []struct {
		Name    string `json:"name"`
		Changes int    `json:"changes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &people); err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].Name != "Alice" {
		t.Errorf("pkg contributors = %+v, want only Alice", people)
	}

	rec = get(h, "/api/file?path=main.go")
	var file struct {
		Git struct {
			Commits int            `json:"commits"`
			Authors map[string]int `json:"authors"`
		} `json:"git"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &file); err != nil {
		t.Fatal(err)
	}
	if file.Git.Commits != 2 || file.Git.Authors["Bob"] != 1 {
		t.Errorf("git info in /api/file = %+v", file.Git)
	}
}