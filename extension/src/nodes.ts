import * as path from 'node:path';
import { dirOf, moduleLabel } from './paths';
import { buildReadingPath } from './readingPath';
import type { FileInfo, RepoMap } from './types';

/**
 * What a sidebar row looks like, with no VS Code types in it. views.ts turns
 * these into TreeItems; keeping this layer pure is what makes it testable.
 */
export interface Node {
  id: string;
  label: string;
  description?: string;
  tooltip?: string;
  icon?: string; // a codicon name, e.g. "play"
  open?: { path: string; line?: number };
  children?: Node[];
}

const MAX_FILES_PER_MODULE = 200;

export function startNodes(map: RepoMap): Node[] {
  const steps = buildReadingPath(map);
  if (steps.length === 0) {
    return [{ id: 'start:none', label: 'Nothing to suggest yet', description: 'no source files were scanned', icon: 'info' }];
  }
  const icon = { entry: 'play', dependency: 'arrow-right', core: 'star-full', large: 'file-code' } as const;
  return steps.map((s) => ({
    id: `start:${s.path}`,
    label: `${s.n}. ${s.title}`,
    description: s.reason,
    tooltip: `${s.path}\n${s.reason}`,
    icon: icon[s.kind],
    open: { path: s.path },
  }));
}

export function hotspotNodes(map: RepoMap): Node[] {
  if (!map.gitAvailable) {
    return [
      {
        id: 'hot:nogit',
        label: 'No git history here',
        description: map.gitError ?? 'not a git repository',
        icon: 'info',
      },
    ];
  }
  const hot = map.hotspots ?? [];
  if (hot.length === 0) {
    return [
      {
        id: 'hot:none',
        label: 'No hotspots found',
        description: 'a shallow clone has no history; try a full clone',
        icon: 'info',
      },
    ];
  }
  return hot.map((h) => ({
    id: `hot:${h.path}`,
    label: path.posix.basename(h.path),
    description: `${h.commits} commit${h.commits === 1 ? '' : 's'} · ${h.lines} lines`,
    tooltip: [
      h.path,
      `${h.commits} commits, ${h.churn} lines changed, ${h.authors} author(s)`,
      h.lastModified ? `last changed ${h.lastModified.slice(0, 10)}` : '',
      'Frequently changed and large: read carefully before editing.',
    ]
      .filter(Boolean)
      .join('\n'),
    icon: 'flame',
    open: { path: h.path },
  }));
}

export function moduleNodes(map: RepoMap): Node[] {
  const files = map.files ?? [];
  const byDir = new Map<string, FileInfo[]>();
  for (const f of files) {
    const d = dirOf(f.path);
    (byDir.get(d) ?? byDir.set(d, []).get(d)!).push(f);
  }
  const importers = new Map<string, Set<string>>();
  for (const e of map.graph?.edges ?? []) {
    if (e.from !== e.to) {
      (importers.get(e.to) ?? importers.set(e.to, new Set()).get(e.to)!).add(e.from);
    }
  }

  const modules = [...byDir.entries()].map(([dir, list]) => ({
    dir,
    list: [...list].sort((a, b) => b.lines - a.lines || a.path.localeCompare(b.path)),
    lines: list.reduce((n, f) => n + f.lines, 0),
    fanIn: importers.get(dir)?.size ?? 0,
  }));
  modules.sort((a, b) => b.lines - a.lines || a.dir.localeCompare(b.dir));

  return modules.map((m) => ({
    id: `mod:${m.dir}`,
    label: moduleLabel(m.dir),
    description: `${m.list.length} files · ${m.lines} lines` + (m.fanIn > 0 ? ` · used by ${m.fanIn}` : ''),
    tooltip: `${moduleLabel(m.dir)}\nimported by ${m.fanIn} module(s)`,
    icon: 'folder',
    children: m.list.slice(0, MAX_FILES_PER_MODULE).map((f) => ({
      id: `file:${f.path}`,
      label: path.posix.basename(f.path),
      description: `${f.lines} lines`,
      tooltip: f.path,
      icon: 'file',
      open: { path: f.path },
    })),
  }));
}