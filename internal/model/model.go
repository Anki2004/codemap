// Package model defines RepoMap, the single data structure that describes a
// repository: files, dependency graph, git hotspots and contributors.
//
// Every front end (the CLI's `map` command, the HTTP server, the VS Code
// extension, the Python RAG service) consumes this one shape.
package model

import (
	"sync"
	"time"

	"github.com/Anki2004/codemap/internal/gitstatus"
	"github.com/Anki2004/codemap/internal/graph"
	"github.com/Anki2004/codemap/internal/scanner"
)

// Options configures Build.
type Options struct {
	Scan scanner.Options
	Git  gitstats.Options
	// Top is the length of the ranked lists (hotspots, core modules,
	// contributors). 0 means 10.
	Top int
}

// RepoMap describes one repository at one moment.
type RepoMap struct {
	Root        string    `json:"root"`
	GeneratedAt time.Time `json:"generatedAt"`

	Files      []scanner.FileInfo `json:"files"`
	TotalLines int                `json:"totalLines"`
	ByLanguage map[string]int     `json:"byLanguage"`

	Graph        *graph.Graph      `json:"graph"`
	MostImported []graph.NodeScore `json:"mostImported"`
	EntryPoints  []string          `json:"entryPoints"`

	// Git information. GitAvailable is false for folders that are not git
	// repositories (or when git is not installed); GitError says why.
	GitAvailable bool                   `json:"gitAvailable"`
	GitError     string                 `json:"gitError,omitempty"`
	Commits      int                    `json:"commits"`
	Hotspots     []gitstats.Hotspot     `json:"hotspots"`
	Contributors []gitstats.Contributor `json:"contributors"`

	// Stats keeps the full per-file history for per-file queries. Not serialised.
	Stats *gitstats.Stats `json:"-"`

	index map[string]int // path -> position in Files
}

// File looks up a scanned file by its slash-separated path relative to Root.
// Only files that were scanned are found, which makes this lookup a safe
// allow-list for anything that serves file contents.
func (m *RepoMap) File(path string) (scanner.FileInfo, bool) {
	i, ok := m.index[path]
	if !ok {
		return scanner.FileInfo{}, false
	}
	return m.Files[i], true
}

// Build scans root, builds the dependency graph and reads git history.
// Reading git history runs concurrently with scanning, since the two are
// independent and git is usually the slowest part.
func Build(root string, opts Options) (*RepoMap, error) {
	top := opts.Top
	if top <= 0 {
		top = 10
	}

	var (
		stats  *gitstats.Stats
		gitErr error
		wg     sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		stats, gitErr = gitstats.Collect(root, opts.Git)
	}()

	res, err := scanner.Scan(root, opts.Scan)
	if err != nil {
		wg.Wait() // do not leave the goroutine running
		return nil, err
	}
	g := graph.Build(root, res.Files)
	wg.Wait() // after this, stats and gitErr are safe to read

	files := res.Files
	if files == nil {
		files = []scanner.FileInfo{} // JSON [] rather than null
	}
	m := &RepoMap{
		Root:         root,
		GeneratedAt:  time.Now().UTC(),
		Files:        files,
		TotalLines:   res.TotalLines,
		ByLanguage:   res.ByLanguage,
		Graph:        g,
		MostImported: g.MostImported(top),
		EntryPoints:  graph.EntryPoints(res.Files),
		Hotspots:     []gitstats.Hotspot{},
		Contributors: []gitstats.Contributor{},
		index:        make(map[string]int, len(files)),
	}
	if m.EntryPoints == nil {
		m.EntryPoints = []string{}
	}
	for i, f := range files {
		m.index[f.Path] = i
	}

	if gitErr != nil {
		m.GitError = gitErr.Error()
		return m, nil
	}
	m.GitAvailable = true
	m.Stats = stats
	m.Commits = stats.Commits
	m.Hotspots = gitstats.Hotspots(res.Files, stats, top)
	m.Contributors = stats.Contributors("", top)
	return m, nil
}