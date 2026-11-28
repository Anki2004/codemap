# codemap

Helps new engineers understand an unfamiliar codebase, fast.

`codemap` is a Go engine that scans a repository and produces a map of it
(languages, largest files, later: dependency graph, git hotspots, entry points).
A thin VS Code extension (TypeScript) shows that map in a sidebar.

> Status: early scaffold. See the roadmap below.

## Quick start

```bash
go run ./cmd/codemap scan .
go run ./cmd/codemap scan --json .
go test ./...
```

## Layout

```
cmd/codemap/        CLI entry point
internal/scanner/   file walking, language detection, line counts
internal/graph/     (week 2) import/dependency graph
internal/gitstats/  (week 4) churn, hotspots, contributors
internal/server/    (week 4) local HTTP API used by the extension
extension/          (week 5) VS Code extension (TypeScript), talks to the Go server
```

## Roadmap

- [x] `scan`: file tree, languages, line counts
- [ ] Dependency graph (Go via `go/parser`, Python/JS via import parsing)
- [ ] Concurrent scanning (goroutines + worker pool) with benchmarks
- [ ] Git hotspots and "who touches this" stats
- [ ] Local HTTP server
- [ ] VS Code sidebar: tree view, "Start here" reading path
- [ ] "Ask the codebase" using RAG (Python service)
