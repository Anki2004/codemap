import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildReadingPath } from '../src/readingPath';
import { f, sampleMap } from './fixtures';

test('entry point first, then what it uses (most shared first), then the core', () => {
  const steps = buildReadingPath(sampleMap());
  assert.deepEqual(
    steps.map((s) => s.path),
    [
      'cmd/app/main.go', // entry
      'internal/util/util.go', // used by entry, imported by 3 modules
      'internal/server/server.go', // used by entry, imported by 1
      'internal/scanner/scanner.go', // core: imported by 2, named like its folder
      'internal/graph/graph.go', // core: imported by 1
    ],
  );
  assert.deepEqual(steps.map((s) => s.kind), ['entry', 'dependency', 'dependency', 'core', 'core']);
  assert.deepEqual(steps.map((s) => s.n), [1, 2, 3, 4, 5]);
});

test('modules nobody imports are not suggested, test files never are', () => {
  const paths = buildReadingPath(sampleMap()).map((s) => s.path);
  assert.ok(!paths.includes('internal/unused/unused.go'));
  assert.ok(!paths.some((p) => p.endsWith('_test.go')));
});

test('every step says why it is there', () => {
  for (const s of buildReadingPath(sampleMap())) {
    assert.ok(s.reason.length > 10, s.path);
  }
});

test('respects the limit and is deterministic', () => {
  const m = sampleMap();
  assert.equal(buildReadingPath(m, 2).length, 2);
  assert.deepEqual(buildReadingPath(m), buildReadingPath(m));
});

test('representative file: folder-named file beats a bigger one', () => {
  const steps = buildReadingPath(sampleMap());
  assert.equal(steps.find((s) => s.module === 'internal/scanner')?.path, 'internal/scanner/scanner.go');
});

test('no entry points: starts from the core', () => {
  const steps = buildReadingPath(sampleMap({ entryPoints: [] }));
  assert.equal(steps[0].kind, 'core');
  assert.equal(steps[0].module, 'internal/util');
});

test('no graph at all: falls back to the largest non-test files', () => {
  const m = sampleMap({
    entryPoints: [],
    graph: { nodes: null, edges: null, external: null },
    files: [f('a_test.go', 999), f('big.go', 500), f('small.go', 5)],
  });
  const steps = buildReadingPath(m);
  assert.deepEqual(steps.map((s) => s.path), ['big.go', 'small.go']);
  assert.equal(steps[0].kind, 'large');
});

test('survives the nulls Go sends for empty slices', () => {
  const m = sampleMap({ files: null, graph: null, entryPoints: null, mostImported: null, hotspots: null });
  assert.deepEqual(buildReadingPath(m), []);
});

test('entry point in the repo root gets a clean title', () => {
  const m = sampleMap({ files: [f('main.go', 10), f('lib/lib.go', 10)], entryPoints: ['main.go'], graph: { nodes: ['.', 'lib'], edges: [{ from: '.', to: 'lib', weight: 1 }], external: {} } });
  const steps = buildReadingPath(m);
  assert.equal(steps[0].title, 'main.go');
  assert.equal(steps[1].path, 'lib/lib.go');
});