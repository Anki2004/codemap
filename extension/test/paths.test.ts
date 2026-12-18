import assert from 'node:assert/strict';
import { test } from 'node:test';
import { isTestPath, safeRelativePath } from '../src/paths';

test('safeRelativePath accepts clean repo paths', () => {
  assert.equal(safeRelativePath('internal/scanner/scanner.go'), 'internal/scanner/scanner.go');
  assert.equal(safeRelativePath('./mux.go'), 'mux.go');
  assert.equal(safeRelativePath('a/b/../c.go'), 'a/c.go');
  assert.equal(safeRelativePath('win\\style\\path.go'), 'win/style/path.go');
});

test('safeRelativePath rejects anything that could leave the repo', () => {
  for (const bad of [
    '',
    '.',
    '..',
    '../secret',
    'a/../../secret',
    '/etc/passwd',
    'C:\\Windows\\win.ini',
    'c:/x',
    '\\\\server\\share\\x',
    'ok\0.go',
  ]) {
    assert.equal(safeRelativePath(bad), undefined, JSON.stringify(bad));
  }
});

test('isTestPath', () => {
  for (const p of ['a/b_test.go', 'tests/x.py', 'test_x.py', 'src/a.test.ts', 'src/a.spec.js', 'testdata/x.go', 'pkg/__tests__/a.js']) {
    assert.ok(isTestPath(p), p);
  }
  for (const p of ['a/b.go', 'latest/x.go', 'contest.py', 'src/attest.ts']) {
    assert.ok(!isTestPath(p), p);
  }
});