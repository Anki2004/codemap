import type { FileInfo, RepoMap } from '../src/types';

export const f = (path: string, lines: number, language = 'Go'): FileInfo => ({
  path,
  language,
  lines,
  size: lines * 30,
});

/** A small repo shaped like a typical Go service: cmd -> server -> scanner/graph -> util. */
export function sampleMap(overrides: Partial<RepoMap> = {}): RepoMap {
  return {
    root: '/repo',
    generatedAt: '2026-12-18T00:00:00Z',
    files: [
      f('cmd/app/main.go', 60),
      f('cmd/app/main_test.go', 20),
      f('internal/server/server.go', 300),
      f('internal/server/server_test.go', 200),
      f('internal/scanner/scanner.go', 400),
      f('internal/scanner/helpers.go', 500),
      f('internal/graph/graph.go', 250),
      f('internal/util/util.go', 40),
      f('internal/unused/unused.go', 900),
    ],
    totalLines: 2670,
    byLanguage: { Go: 2670 },
    graph: {
      nodes: ['cmd/app', 'internal/server', 'internal/scanner', 'internal/graph', 'internal/util', 'internal/unused'],
      edges: [
        { from: 'cmd/app', to: 'internal/server', weight: 1 },
        { from: 'cmd/app', to: 'internal/util', weight: 1 },
        { from: 'internal/server', to: 'internal/scanner', weight: 2 },
        { from: 'internal/server', to: 'internal/graph', weight: 1 },
        { from: 'internal/server', to: 'internal/util', weight: 1 },
        { from: 'internal/graph', to: 'internal/scanner', weight: 1 },
        { from: 'internal/graph', to: 'internal/util', weight: 1 },
      ],
      external: {},
    },
    mostImported: [],
    entryPoints: ['cmd/app/main.go'],
    gitAvailable: true,
    commits: 10,
    hotspots: [
      {
        path: 'internal/scanner/scanner.go',
        language: 'Go',
        lines: 400,
        commits: 9,
        churn: 300,
        authors: 2,
        lastModified: '2026-12-01T10:00:00Z',
        score: 3600,
      },
    ],
    contributors: [],
    ...overrides,
  };
}