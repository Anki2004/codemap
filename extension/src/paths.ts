import * as path from 'node:path';

/**
 * Turns a path that came over the network (a citation, a hotspot) into a safe
 * repo-relative, slash-separated path, or returns undefined.
 *
 * We never open anything the user did not ask for: absolute paths, drive
 * letters, UNC paths and anything that climbs out of the repo with ".." are
 * rejected, even though both services should only ever send clean paths.
 */
export function safeRelativePath(raw: string): string | undefined {
  if (!raw || raw.includes('\0')) {
    return undefined;
  }
  const p = raw.replace(/\\/g, '/');
  if (p.startsWith('/') || /^[A-Za-z]:/.test(p)) {
    return undefined;
  }
  const clean = path.posix.normalize(p);
  if (clean === '.' || clean === '..' || clean.startsWith('../')) {
    return undefined;
  }
  return clean;
}

/** "internal/scanner" -> "scanner", "." -> "(root)" */
export function moduleLabel(dir: string): string {
  return dir === '.' || dir === '' ? '(root)' : dir;
}

export function dirOf(filePath: string): string {
  return path.posix.dirname(filePath);
}

export function isTestPath(p: string): boolean {
  const lower = p.toLowerCase();
  const base = path.posix.basename(lower);
  return (
    base.endsWith('_test.go') ||
    base.startsWith('test_') ||
    base.endsWith('_test.py') ||
    /\.(test|spec)\.[cm]?[jt]sx?$/.test(base) ||
    /(^|\/)(tests?|__tests__|testdata|fixtures?|mocks?)\//.test(lower)
  );
}