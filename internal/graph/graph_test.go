package graph

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Anki2004/codemap/internal/scanner"
)

// sample is a tiny fake repo (Go + Python + JS) where we know the exact
// expected graph. See testdata/sample.
var sample = filepath.Join("..", "..", "testdata", "sample")

func buildSample(t *testing.T) (*Graph, []scanner.FileInfo) {
	t.Helper()
	res, err := scanner.Scan(sample, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return Build(sample, res.Files), res.Files
}

func TestBuildEdges(t *testing.T) {
	g, _ := buildSample(t)

	got := map[string]int{}
	for _, e := range g.Edges {
		got[e.From+" -> "+e.To] = e.Weight
	}
	want := map[string]int{
		// Go
		"cmd/app -> internal/store":       1,
		"cmd/app -> internal/util":        1,
		"internal/store -> internal/util": 1,
		// Python (two imports from api into core; core importing itself is dropped)
		"py/service/api -> py/service/core": 2,
		// JavaScript
		"web/src -> web/src/ui":     1,
		"web/src -> web/src/lib":    1,
		"web/src/ui -> web/src/lib": 1,
	}
	if !maps.Equal(got, want) {
		t.Errorf("edges mismatch\ngot:  %v\nwant: %v", got, want)
	}
}

func TestExternal(t *testing.T) {
	g, _ := buildSample(t)

	want := map[string]int{"github.com/google/uuid": 1, "react": 1}
	if !maps.Equal(g.External, want) {
		t.Errorf("external = %v, want %v", g.External, want)
	}
}

func TestMostImported(t *testing.T) {
	g, _ := buildSample(t)

	top := g.MostImported(2)
	if len(top) != 2 {
		t.Fatalf("got %d results, want 2", len(top))
	}
	// internal/util and web/src/lib are each imported by 2 different modules;
	// ties break on import count, then name.
	if top[0].Name != "internal/util" || top[0].FanIn != 2 {
		t.Errorf("top[0] = %+v", top[0])
	}
	if top[1].Name != "web/src/lib" || top[1].FanIn != 2 {
		t.Errorf("top[1] = %+v", top[1])
	}
}

func TestEntryPoints(t *testing.T) {
	_, files := buildSample(t)

	got := EntryPoints(files)
	want := []string{"cmd/app/main.go", "web/src/index.js"}
	if !slices.Equal(got, want) {
		t.Errorf("EntryPoints = %v, want %v", got, want)
	}
}