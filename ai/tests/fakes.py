"""A tiny in-memory repository and stand-ins for the Go server and the LLM."""

from __future__ import annotations

from codemap_ai.client import CodemapError
from codemap_ai.llm import LLMError

FILES = {
    "scanner/scanner.go": '''package scanner

import "sync"

// countConcurrent is a worker pool: a feeder goroutine sends files to N workers
// and a collector gathers the line counts.
func countConcurrent(cands []candidate, workers int) []FileInfo {
	jobs := make(chan candidate)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go worker(jobs, &wg)
	}
	return nil
}

// countLines counts newline bytes in large chunks using a pooled buffer.
func countLines(path string) (int, error) {
	return 0, nil
}
''',
    "server/server.go": '''package server

// auth requires a bearer token and compares it in constant time.
func (s *Server) auth(next http.Handler) http.Handler {
	return next
}

// handleFile serves only paths that the scanner found, which blocks path traversal.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
}
''',
    "gitignore/gitignore.go": '''package gitignore

// Parse reads .gitignore rules: globs, directory-only patterns and negation.
func Parse(r io.Reader) *Matcher {
	return nil
}
''',
    "cmd/main.go": "package main\n\nfunc main() {\n\trun()\n}\n",
    "README.md": "# demo\n\nA tool that scans repositories.\n",
}

LANG = {"go": "Go", "md": "Markdown"}


def repo_map() -> dict:
    files = [
        {"path": p, "language": LANG[p.rsplit(".", 1)[1]], "lines": len(c.splitlines()), "size": len(c)}
        for p, c in FILES.items()
    ]
    return {
        "root": "/demo",
        "files": files,
        "totalLines": sum(f["lines"] for f in files),
        "byLanguage": {"Go": 40, "Markdown": 3},
        "graph": {
            "nodes": ["cmd", "scanner", "server"],
            "edges": [
                {"from": "server", "to": "scanner", "weight": 2},
                {"from": "cmd", "to": "server", "weight": 1},
            ],
            "external": {},
        },
        "mostImported": [{"name": "scanner", "fanIn": 1, "imports": 2}],
        "entryPoints": ["cmd/main.go"],
        "gitAvailable": True,
        "commits": 12,
        "hotspots": [{"path": "scanner/scanner.go", "commits": 5, "lines": 22}],
        "contributors": [{"name": "Alice", "changes": 9, "files": 4}],
    }


class FakeClient:
    """Stands in for CodemapClient (the Go server)."""

    def __init__(self, fail: bool = False) -> None:
        self.fail = fail
        self.contributor_calls: list[str] = []

    def repo_map(self, refresh: bool = False) -> dict:
        if self.fail:
            raise CodemapError("cannot reach codemap server: down")
        return repo_map()

    def file(self, path: str) -> dict:
        if path not in FILES:
            raise CodemapError(f"GET /api/file -> 404: {path}")
        return {"path": path, "content": FILES[path]}

    def contributors(self, path: str = "") -> list[dict]:
        self.contributor_calls.append(path)
        return [{"name": "Alice", "changes": 4, "files": 2}, {"name": "Bob", "changes": 1, "files": 1}]


class FakeLLM:
    """Returns canned text and records the prompts it was given."""

    def __init__(self, reply: str = "It is handled in [1].", fail: bool = False) -> None:
        self.reply, self.fail = reply, fail
        self.calls: list[tuple[str, str]] = []

    def complete(self, system: str, user: str, max_tokens: int = 700) -> str:
        self.calls.append((system, user))
        if self.fail:
            raise LLMError("model down")
        return self.reply