// Package gitstats turns `git log` output into answers to two onboarding
// questions: "which files are risky?" (hotspots) and "who knows this code?"
// (contributors).
//
// The package runs the git command-line tool rather than reimplementing git.
// Parsing is separated from running (Parse takes an io.Reader) so it can be
// tested with plain strings, no repository needed.
package gitstats

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Anki2004/codemap/internal/scanner"
)

// Errors callers can test for with errors.Is.
var (
	ErrNoGit    = errors.New("git is not installed or not on PATH")
	ErrNotARepo = errors.New("not a git repository")
)

// Options limits how much history is read.
type Options struct {
	// Since is any date git understands: "1 year ago", "2025-01-01".
	// Empty means the whole history (slow on big repositories).
	Since string
	// MaxCommits stops after this many commits. 0 means no limit.
	MaxCommits int
}

// FileStats is the history of one file.
type FileStats struct {
	Path         string         `json:"path"`
	Commits      int            `json:"commits"`
	Added        int            `json:"added"`
	Deleted      int            `json:"deleted"`
	LastModified time.Time      `json:"lastModified"`
	Authors      map[string]int `json:"authors"` // author name -> commits that touched this file
}

// Churn is the total number of lines added and removed.
func (f *FileStats) Churn() int { return f.Added + f.Deleted }

// Stats is the parsed history of a repository.
type Stats struct {
	Commits int                   `json:"commits"`
	Files   map[string]*FileStats `json:"files"` // keyed by slash-separated path
}

// headerPrefix marks the start of each commit in our custom log format.
const headerPrefix = "@@@"

// Parse reads the output of
//
//	git log --numstat --format=@@@%an%x09%at
//
// which looks like:
//
//	@@@Alice<TAB>1700000000
//
//	3<TAB>1<TAB>main.go
//	-<TAB>-<TAB>logo.png
func Parse(r io.Reader) (*Stats, error) {
	st := &Stats{Files: map[string]*FileStats{}}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var (
		author   string
		when     time.Time
		inCommit bool
	)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, headerPrefix):
			name, ts, _ := strings.Cut(line[len(headerPrefix):], "\t")
			secs, _ := strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
			author, when, inCommit = name, time.Unix(secs, 0).UTC(), true
			st.Commits++
		case line == "" || !inCommit:
			continue
		default:
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) != 3 {
				continue
			}
			// Binary files show "-" instead of numbers; Atoi fails and gives 0.
			added, _ := strconv.Atoi(parts[0])
			deleted, _ := strconv.Atoi(parts[1])
			st.record(parts[2], author, when, added, deleted)
		}
	}
	return st, sc.Err()
}

func (s *Stats) record(file, author string, when time.Time, added, deleted int) {
	fs := s.Files[file]
	if fs == nil {
		fs = &FileStats{Path: file, Authors: map[string]int{}}
		s.Files[file] = fs
	}
	fs.Commits++
	fs.Added += added
	fs.Deleted += deleted
	fs.Authors[author]++
	if when.After(fs.LastModified) {
		fs.LastModified = when
	}
}

// Collect runs git in root and returns the parsed history.
// Paths are relative to root, matching scanner.FileInfo.Path.
func Collect(root string, opts Options) (*Stats, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, ErrNoGit
	}

	args := []string{
		"-C", root,
		"-c", "core.quotepath=off", // print non-ASCII file names as-is
		"log",
		"--no-merges",
		"--no-renames",
		"--relative", // paths relative to root, even if root is a subfolder of the repo
		"--numstat",
		"--format=" + headerPrefix + "%an%x09%at",
	}
	if opts.Since != "" {
		args = append(args, "--since="+opts.Since)
	}
	if opts.MaxCommits > 0 {
		args = append(args, "--max-count="+strconv.Itoa(opts.MaxCommits))
	}

	cmd := exec.Command("git", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	st, parseErr := Parse(stdout)
	io.Copy(io.Discard, stdout) // never leave git blocked on a full pipe
	if err := cmd.Wait(); err != nil {
		msg := stderr.String()
		switch {
		case strings.Contains(msg, "not a git repository"):
			return nil, ErrNotARepo
		case strings.Contains(msg, "does not have any commits yet"):
			return &Stats{Files: map[string]*FileStats{}}, nil
		}
		return nil, fmt.Errorf("git log: %w: %s", err, strings.TrimSpace(msg))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	return st, nil
}

// Hotspot is a file that is both large and frequently changed: the classic
// place where bugs and merge conflicts concentrate.
type Hotspot struct {
	Path         string    `json:"path"`
	Language     string    `json:"language"`
	Lines        int       `json:"lines"`
	Commits      int       `json:"commits"`
	Churn        int       `json:"churn"`
	Authors      int       `json:"authors"`
	LastModified time.Time `json:"lastModified"`
	Score        float64   `json:"score"`
}

// Hotspots ranks the files that still exist (files) by Score = commits x lines.
// Files deleted from the working tree are ignored because they are not in files.
// n <= 0 means all.
func Hotspots(files []scanner.FileInfo, st *Stats, n int) []Hotspot {
	out := []Hotspot{}
	if st == nil {
		return out
	}
	for _, f := range files {
		fs := st.Files[f.Path]
		if fs == nil || fs.Commits == 0 || f.Lines == 0 {
			continue
		}
		out = append(out, Hotspot{
			Path:         f.Path,
			Language:     f.Language,
			Lines:        f.Lines,
			Commits:      fs.Commits,
			Churn:        fs.Churn(),
			Authors:      len(fs.Authors),
			LastModified: fs.LastModified,
			Score:        float64(fs.Commits) * float64(f.Lines),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Path < out[j].Path
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// Contributor is a person who changed code in some folder.
type Contributor struct {
	Name    string `json:"name"`
	Changes int    `json:"changes"` // number of (commit, file) edits in the folder
	Files   int    `json:"files"`   // distinct files they edited
}

// Contributors ranks who changed files under dir ("" or "." = whole repo).
// Ask these people first when you are new to that part of the code.
// n <= 0 means all.
func (s *Stats) Contributors(dir string, n int) []Contributor {
	dir = strings.Trim(path.Clean(strings.ReplaceAll(dir, `\`, "/")), "/")
	if dir == "." {
		dir = ""
	}
	prefix := dir + "/"

	changes := map[string]int{}
	files := map[string]int{}
	for p, fs := range s.Files {
		if dir != "" && p != dir && !strings.HasPrefix(p, prefix) {
			continue
		}
		for author, c := range fs.Authors {
			changes[author] += c
			files[author]++
		}
	}

	out := make([]Contributor, 0, len(changes))
	for name, c := range changes {
		out = append(out, Contributor{Name: name, Changes: c, Files: files[name]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Changes != out[j].Changes {
			return out[i].Changes > out[j].Changes
		}
		return out[i].Name < out[j].Name
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}