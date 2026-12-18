import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hotspotNodes, moduleNodes, startNodes } from '../src/nodes';
import { sampleMap } from './fixtures';

test('start nodes are numbered and open a file', () => {
  const nodes = startNodes(sampleMap());
  assert.match(nodes[0].label, /^1\. /);
  assert.equal(nodes[0].open?.path, 'cmd/app/main.go');
  assert.equal(nodes[0].icon, 'play');
});

test('hotspot nodes show commits and lines', () => {
  const [h] = hotspotNodes(sampleMap());
  assert.equal(h.label, 'scanner.go');
  assert.equal(h.description, '9 commits · 400 lines');
  assert.equal(h.open?.path, 'internal/scanner/scanner.go');
  assert.match(h.tooltip ?? '', /last changed 2026-12-01/);
});

test('hotspots explain themselves when there is no git or no history', () => {
  const [noGit] = hotspotNodes(sampleMap({ gitAvailable: false, gitError: 'not a git repository' }));
  assert.equal(noGit.label, 'No git history here');
  assert.equal(noGit.open, undefined);
  const [shallow] = hotspotNodes(sampleMap({ hotspots: [] }));
  assert.match(shallow.description ?? '', /shallow clone/);
});

test('module nodes: biggest first, files nested, fan-in shown', () => {
  const nodes = moduleNodes(sampleMap());
  assert.equal(nodes[0].label, 'internal/scanner'); // 900 lines, ties broken by name
  assert.match(nodes[0].description ?? '', /2 files · 900 lines · used by 2/);
  assert.deepEqual(nodes[0].children?.map((c) => c.label), ['helpers.go', 'scanner.go']);
  assert.equal(nodes[0].children?.[0].open?.path, 'internal/scanner/helpers.go');
});

test('ids are unique, so the tree keeps its expansion state', () => {
  const ids: string[] = [];
  const walk = (ns: { id: string; children?: unknown }[]) =>
    ns.forEach((n) => {
      ids.push(n.id);
      walk((n.children as { id: string }[] | undefined) ?? []);
    });
  walk(moduleNodes(sampleMap()));
  assert.equal(new Set(ids).size, ids.length);
});