package gitstats

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Anki2004/codemap/internal/scanner"
	"github.com/Anki2004/codemap/internal/testutil"
)

// A canned `git log` output: no repository needed to test the parser.
const sampleLog = "@@@Alice\t1700000000\n" +
	"\n" +
	"3\t1\tmain.go\n" +
	"10\t0\tpkg/a.go\n" +
	"-\t-\timage.png\n" +
	"\n" +
	"@@@Bob\t1700100000\n" +
	"\n" +
	"2\t2\tmain.go\n" +
	"\n" +
	"@@@Alice\t1700200000\n" +
	"\n" +
	"1\t0\tpkg/a.go\n"

func TestParse(t *testing.T) {
	st, err := Parse(strings.NewReader(sampleLog))
	if err != nil {
		t.Fatal(err)
	}
	if st.Commits != 3 {
		t.Errorf("Commits = %d, want 3", st.Commits)
	}

	m := st.Files["main.go"]
	if m == nil {
		t.Fatal("main.go missing")
	}
	if m.Commits != 2 || m.Added != 5 || m.Deleted != 3 || m.Churn() != 8 {
		t.Errorf("main.go = %+v", m)
	}
	if m.Authors["Alice"] != 1 || m.Authors["Bob"] != 1 {
		t.Errorf("main.go authors = %v", m.Authors)
	}
	if want := time.Unix(1700100000, 0).UTC(); !m.LastModified.Equal(want) {
		t.Errorf("main.go LastModified = %v, want %v", m.LastModified, want)
	}

	a := st.Files["pkg/a.go"]
	if a.Commits != 2 || a.Added != 11 {
		t.Errorf("pkg/a.go = %+v", a)
	}

	img := st.Files["image.png"] // binary: counted as a commit, zero lines
	if img == nil || img.Commits != 1 || img.Churn() != 0 {
		t.Errorf("image.png = %+v", img)
	}
}

func TestParseEmpty(t *testing.T) {
	st, err := Parse(strings.NewReader(""))
	if err != nil || st.Commits != 0 || len(st.Files) != 0 {
		t.Errorf("got %+v, %v", st, err)
	}
}

func TestHotspots(t *testing.T) {
	st, _ := Parse(strings.NewReader(sampleLog))
	files := []scanner.FileInfo{
		{Path: "main.go", Language: "Go", Lines: 100},
		{Path: "pkg/a.go", Language: "Go", Lines: 10},
		{Path: "never_committed.go", Language: "Go", Lines: 999}, // no history: ignored
	}

	got := Hotspots(files, st, 0)
	if len(got) != 2 {
		t.Fatalf("got %d hotspots, want 2: %+v", len(got), got)
	}
	if got[0].Path != "main.go" || got[0].Score != 200 {
		t.Errorf("got[0] = %+v, want main.go score 200", got[0])
	}
	if got[1].Path != "pkg/a.go" || got[1].Score != 20 {
		t.Errorf("got[1] = %+v, want pkg/a.go score 20", got[1])
	}
	if top := Hotspots(files, st, 1); len(top) != 1 {
		t.Errorf("n=1 returned %d", len(top))
	}
	if got := Hotspots(files, nil, 5); got == nil || len(got) != 0 {
		t.Errorf("nil stats should give an empty, non-nil slice, got %v", got)
	}
}

func TestContributors(t *testing.T) {
	st, _ := Parse(strings.NewReader(sampleLog))

	// Whole repo: Alice made 4 file edits (main.go once, pkg/a.go twice,
	// image.png once) across 3 files; Bob made 1.
	all := st.Contributors("", 0)
	if len(all) != 2 || all[0].Name != "Alice" || all[0].Changes != 4 || all[0].Files != 3 {
		t.Errorf("all = %+v", all)
	}

	// Only pkg/: Alice alone.
	pkg := st.Contributors("pkg", 0)
	if len(pkg) != 1 || pkg[0].Name != "Alice" || pkg[0].Changes != 2 || pkg[0].Files != 1 {
		t.Errorf("pkg = %+v", pkg)
	}

	// "pk" must not match the "pkg" folder (prefix needs a slash boundary).
	if got := st.Contributors("pk", 0); len(got) != 0 {
		t.Errorf("pk = %+v, want none", got)
	}
}

// ---- tests that run the real git binary ----

func TestCollectRealRepo(t *testing.T) {
	repo := testutil.NewRepo(t)
	repo.Commit("Alice", map[string]string{
		"main.go":   "package main\n",
		"pkg/a.go":  "package pkg\n",
		"notes.txt": "hello\n",
	})
	repo.Commit("Bob", map[string]string{
		"main.go": "package main\n\nfunc main() {}\n",
	})

	st, err := Collect(repo.Dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Commits != 2 {
		t.Errorf("Commits = %d, want 2", st.Commits)
	}
	m := st.Files["main.go"]
	if m == nil || m.Commits != 2 || m.Authors["Alice"] != 1 || m.Authors["Bob"] != 1 {
		t.Errorf("main.go = %+v", m)
	}
	if a := st.Files["pkg/a.go"]; a == nil || a.Commits != 1 {
		t.Errorf("pkg/a.go = %+v", a)
	}
}

func TestCollectSubfolderPathsAreRelative(t *testing.T) {
	repo := testutil.NewRepo(t)
	repo.Commit("Alice", map[string]string{
		"app/main.go": "package main\n",
		"other/x.go":  "package other\n",
	})

	// Scanning only the app/ subfolder: paths must be relative to it.
	st, err := Collect(repo.Dir+"/app", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Files["main.go"] == nil {
		t.Errorf("expected main.go relative to app/, got %v", keys(st.Files))
	}
	if st.Files["other/x.go"] != nil {
		t.Error("files outside the scanned folder must not appear")
	}
}

func TestCollectNotARepo(t *testing.T) {
	testutil.RequireGit(t)
	_, err := Collect(t.TempDir(), Options{})
	if !errors.Is(err, ErrNotARepo) {
		t.Errorf("err = %v, want ErrNotARepo", err)
	}
}

func TestCollectEmptyRepo(t *testing.T) {
	repo := testutil.NewRepo(t) // initialised but no commits
	st, err := Collect(repo.Dir, Options{})
	if err != nil {
		t.Fatalf("empty repo should not be an error, got %v", err)
	}
	if st.Commits != 0 {
		t.Errorf("Commits = %d, want 0", st.Commits)
	}
}

func keys(m map[string]*FileStats) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}