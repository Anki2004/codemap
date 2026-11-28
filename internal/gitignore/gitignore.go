// Package gitignore implements a small subset of .gitignore matching.
//
// Supported:
//   - blank lines and # comments
//   - simple globs (*, ?, [abc]) via path.Match
//   - trailing "/"  -> pattern matches directories only
//   - leading "/" or a "/" in the middle -> pattern is anchored to the repo root
//   - leading "!"   -> negation (re-include)
//
// NOT supported (good exercises for later): "**" patterns, nested .gitignore
// files, escaping with backslash, .git/info/exclude.
package gitignore

import (
	"bufio"
	"io"
	"os"
	"path"
	"strings"
)

type rule struct {
	pattern  string
	negate   bool
	dirOnly  bool
	anchored bool
}

// Matcher decides whether a path is ignored. The zero value ignores nothing.
type Matcher struct {
	rules []rule
}

// Parse reads .gitignore content from r.
func Parse(r io.Reader) *Matcher {
	m := &Matcher{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		var ru rule
		if strings.HasPrefix(line, "!") {
			ru.negate = true
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			ru.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if strings.HasPrefix(line, "/") {
			ru.anchored = true
			line = strings.TrimPrefix(line, "/")
		} else if strings.Contains(line, "/") {
			ru.anchored = true
		}
		if line == "" {
			continue
		}
		ru.pattern = line
		m.rules = append(m.rules, ru)
	}
	return m
}

// Load parses the file at path. A missing file is not an error: it simply
// yields a Matcher that ignores nothing.
func Load(filePath string) (*Matcher, error) {
	f, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return &Matcher{}, nil
		}
		return nil, err
	}
	defer f.Close()
	return Parse(f), nil
}

// Match reports whether rel (a slash-separated path relative to the repo
// root) is ignored. Later rules override earlier ones, like real gitignore.
func (m *Matcher) Match(rel string, isDir bool) bool {
	if m == nil {
		return false
	}
	ignored := false
	for _, r := range m.rules {
		if r.matches(rel, isDir) {
			ignored = !r.negate
		}
	}
	return ignored
}

func (r rule) matches(rel string, isDir bool) bool {
	if r.dirOnly && !isDir {
		return false
	}
	target := path.Base(rel) // unanchored: match the name at any depth
	if r.anchored {
		target = rel // anchored: match the full path from the root
	}
	ok, err := path.Match(r.pattern, target)
	return err == nil && ok
}
