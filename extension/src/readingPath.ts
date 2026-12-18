import * as path from 'node:path';
import { dirOf, isTestPath, moduleLabel } from './paths';
import type { FileInfo, RepoMap } from './types';

export type StepKind = 'entry' | 'dependency' | 'core' | 'large';

export interface ReadingStep {
  n: number;
  kind: StepKind;
  module: string; // folder this step belongs to ("." = repo root)
  path: string; // the file to open
  title: string;
  reason: string;
}

/**
 * "Start here": an ordered list of files a newcomer should read first.
 *
 *   1. entry points, where execution begins;
 *   2. what the entry points import, most-shared first;
 *   3. the most widely imported modules overall (the shared core);
 *   4. if the repo has no graph at all, its largest non-test files.
 *
 * It is a heuristic over the Go engine's data, not an oracle. Every step says
 * why it is on the list, so a wrong suggestion is at least an explainable one.
 * Pure function: no I/O, same input gives the same output.
 */
export function buildReadingPath(map: RepoMap, limit = 8): ReadingStep[] {
  const files = map.files ?? [];
  const edges = map.graph?.edges ?? [];

  const byDir = new Map<string, FileInfo[]>();
  for (const f of files) {
    const d = dirOf(f.path);
    const list = byDir.get(d);
    if (list) {
      list.push(f);
    } else {
      byDir.set(d, [f]);
    }
  }

  // Distinct importers per module, computed from the edges (the map's own
  // mostImported list is cut to the top N).
  const importers = new Map<string, Set<string>>();
  const imports = new Map<string, Set<string>>();
  for (const e of edges) {
    if (e.from === e.to) {
      continue;
    }
    (importers.get(e.to) ?? importers.set(e.to, new Set()).get(e.to)!).add(e.from);
    (imports.get(e.from) ?? imports.set(e.from, new Set()).get(e.from)!).add(e.to);
  }
  const fanIn = (m: string) => importers.get(m)?.size ?? 0;

  const steps: ReadingStep[] = [];
  const seenModules = new Set<string>();
  const seenPaths = new Set<string>();

  const add = (kind: StepKind, module: string, file: string, reason: string): boolean => {
    if (steps.length >= limit || seenPaths.has(file)) {
      return false;
    }
    seenPaths.add(file);
    seenModules.add(module);
    steps.push({
      n: steps.length + 1,
      kind,
      module,
      path: file,
      title: `${moduleLabel(module)}/${path.posix.basename(file)}`.replace(/^\(root\)\//, ''),
      reason,
    });
    return true;
  };

  // 1. entry points: shallow ones first (cmd/app/main.go before tools/x/y/main.go)
  const entries = [...(map.entryPoints ?? [])]
    .filter((p) => !isTestPath(p))
    .sort((a, b) => depth(a) - depth(b) || a.localeCompare(b))
    .slice(0, 3);
  for (const e of entries) {
    add('entry', dirOf(e), e, 'entry point: execution starts here');
  }

  // 2. what the entry points use
  const entryModules = [...new Set(entries.map(dirOf))];
  const used = new Set<string>();
  for (const m of entryModules) {
    for (const dep of imports.get(m) ?? []) {
      used.add(dep);
    }
  }
  const rankModules = (names: Iterable<string>): string[] =>
    [...names].sort((a, b) => fanIn(b) - fanIn(a) || a.localeCompare(b));

  for (const dep of rankModules(used)) {
    if (seenModules.has(dep)) {
      continue;
    }
    const file = representativeFile(byDir.get(dep), map.entryPoints ?? []);
    if (file) {
      add('dependency', dep, file, `used by an entry point; imported by ${fanIn(dep)} module(s)`);
    }
  }

  // 3. the shared core
  const everyModule = new Set<string>([...(map.graph?.nodes ?? []), ...importers.keys(), ...byDir.keys()]);
  for (const m of rankModules(everyModule)) {
    if (fanIn(m) === 0) {
      break; // sorted by fan-in: the rest are imported by nobody
    }
    if (seenModules.has(m)) {
      continue;
    }
    const file = representativeFile(byDir.get(m), map.entryPoints ?? []);
    if (file) {
      add('core', m, file, `core module: imported by ${fanIn(m)} other module(s)`);
    }
  }

  // 4. no usable graph: fall back to the biggest source files
  if (steps.length === 0) {
    const biggest = files
      .filter((f) => !isTestPath(f.path))
      .sort((a, b) => b.lines - a.lines || a.path.localeCompare(b.path));
    for (const f of biggest) {
      add('large', dirOf(f.path), f.path, `one of the largest files (${f.lines} lines)`);
    }
  }
  return steps;
}

function depth(p: string): number {
  return p.split('/').length;
}

/**
 * The one file to open for a module: the one named like the folder (scanner/scanner.go),
 * else main/index/mod, else the largest non-test file, else the largest file.
 */
export function representativeFile(files: FileInfo[] | undefined, entryPoints: string[]): string | undefined {
  if (!files || files.length === 0) {
    return undefined;
  }
  const real = files.filter((f) => !isTestPath(f.path));
  const pool = real.length > 0 ? real : files;
  const dirName = path.posix.basename(dirOf(pool[0].path));
  const stem = (f: FileInfo) => path.posix.basename(f.path, path.posix.extname(f.path));

  const score = (f: FileInfo): number => {
    let s = 0;
    if (stem(f) === dirName) {
      s += 3;
    } else if (['main', 'index', 'mod', '__init__'].includes(stem(f))) {
      s += 2;
    }
    if (entryPoints.includes(f.path)) {
      s += 1;
    }
    return s;
  };
  return [...pool].sort(
    (a, b) => score(b) - score(a) || b.lines - a.lines || a.path.localeCompare(b.path),
  )[0].path;
}