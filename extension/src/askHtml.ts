import type { Answer } from './types';

export interface AskView {
  question: string;
  loading?: boolean;
  error?: string;
  answer?: Answer;
}

export function escapeHtml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

const MODE_TEXT: Record<string, string> = {
  tool: 'answered from git and graph data (no guessing)',
  rag: 'answered from code search',
  abstain: 'no good match found',
};

/**
 * The HTML for the "Ask the codebase" panel. Everything that came from the
 * network is escaped before it goes in, and the only script is the small
 * static one at the bottom (guarded by a nonce in the Content-Security-Policy).
 */
export function renderAskHtml(view: AskView, nonce: string, cspSource: string): string {
  const csp = [
    "default-src 'none'",
    `style-src ${cspSource} 'unsafe-inline'`,
    `script-src 'nonce-${nonce}'`,
  ].join('; ');

  let body: string;
  if (view.loading) {
    body = '<p class="muted">Searching the codebase…</p>';
  } else if (view.error) {
    body = `<p class="error">${escapeHtml(view.error)}</p>`;
  } else if (view.answer) {
    body = renderAnswer(view.answer);
  } else {
    body = '';
  }

  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta http-equiv="Content-Security-Policy" content="${csp}">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Ask the codebase</title>
<style>
  body { font-family: var(--vscode-font-family); color: var(--vscode-foreground); padding: 12px 20px; line-height: 1.5; }
  h2 { font-size: 1.1em; margin: 0 0 12px; }
  .answer { white-space: pre-wrap; margin: 8px 0 16px; }
  .muted { color: var(--vscode-descriptionForeground); }
  .error { color: var(--vscode-errorForeground); white-space: pre-wrap; }
  .warn { color: var(--vscode-editorWarning-foreground); }
  .badge { font-size: 0.85em; color: var(--vscode-descriptionForeground); }
  a { color: var(--vscode-textLink-foreground); cursor: pointer; }
  ul.sources { list-style: none; padding-left: 0; }
  ul.sources li { margin: 2px 0; font-family: var(--vscode-editor-font-family); font-size: 0.9em; }
  ul.sources li.unused { opacity: 0.6; }
  details { margin-top: 16px; }
  pre { overflow-x: auto; background: var(--vscode-textCodeBlock-background); padding: 8px; }
</style>
</head>
<body>
<h2>${escapeHtml(view.question)}</h2>
${body}
<script nonce="${nonce}">
  const vscode = acquireVsCodeApi();
  document.addEventListener('click', (e) => {
    const a = e.target.closest('a[data-path]');
    if (!a) return;
    e.preventDefault();
    vscode.postMessage({ type: 'open', path: a.dataset.path, line: Number(a.dataset.line) || undefined });
  });
</script>
</body>
</html>`;
}

function isOpenable(c: Answer['citations'][number]): boolean {
  return c.kind === 'code' && c.path !== '' && c.start_line > 0;
}

function renderAnswer(a: Answer): string {
  const byN = new Map(a.citations.map((c) => [c.n, c]));

  // Escape first, then turn [n] into links. The inserted markup is ours, and
  // [n] only links when source n exists and points at a real code location.
  const text = escapeHtml(a.answer).replace(/\[(\d+)\]/g, (whole, digits: string) => {
    const c = byN.get(Number(digits));
    return c && isOpenable(c)
      ? `<a href="#" data-path="${escapeHtml(c.path)}" data-line="${c.start_line}">[${digits}]</a>`
      : whole;
  });

  const sources = a.citations
    .map((c) => {
      const label = escapeHtml(c.label);
      const link = isOpenable(c)
        ? `<a href="#" data-path="${escapeHtml(c.path)}" data-line="${c.start_line}">${label}</a>`
        : label;
      return `<li class="${c.cited ? 'used' : 'unused'}">[${c.n}] ${link}</li>`;
    })
    .join('\n');

  const modeText = MODE_TEXT[a.mode] ?? a.mode;
  const warn = a.grounded
    ? ''
    : '<p class="warn">⚠ Some citations in this answer do not match its sources. Treat it with care.</p>';

  return `<p class="badge">${escapeHtml(modeText)}</p>
${warn}
<div class="answer">${text}</div>
${a.citations.length > 0 ? `<h3>Sources</h3>\n<ul class="sources">\n${sources}\n</ul>` : ''}
<details><summary class="muted">How this was answered</summary>
<pre>${escapeHtml(JSON.stringify(a.trace, null, 2))}</pre>
</details>`;
}