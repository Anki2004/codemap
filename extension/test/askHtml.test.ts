import assert from 'node:assert/strict';
import { test } from 'node:test';
import { escapeHtml, renderAskHtml } from '../src/askHtml';
import type { Answer } from '../src/types';

const answer = (over: Partial<Answer> = {}): Answer => ({
  question: 'q',
  answer: 'The pool is in the scanner [1] and see [2] and [9].',
  mode: 'rag',
  grounded: true,
  citations: [
    { n: 1, label: 'scanner/scanner.go:10-50', path: 'scanner/scanner.go', start_line: 10, end_line: 50, kind: 'code', cited: true },
    { n: 2, label: 'module scanner', path: 'scanner', start_line: 0, end_line: 0, kind: 'module', cited: true },
  ],
  trace: [{ step: 'route', intent: 'search' }],
  ...over,
});

const render = (a: Answer) => renderAskHtml({ question: a.question, answer: a }, 'NONCE', 'vscode-resource:');

test('escapeHtml', () => {
  assert.equal(escapeHtml(`<a href="x">&'`), '&lt;a href=&quot;x&quot;&gt;&amp;&#39;');
});

test('only [n] that point at a real code location become links', () => {
  const html = render(answer());
  assert.match(html, /<a href="#" data-path="scanner\/scanner.go" data-line="10">\[1\]<\/a>/);
  assert.ok(html.includes('and see [2] and [9].'), 'module citation and unknown citation stay as plain text');
});

test('model output cannot inject markup', () => {
  const html = render(answer({ answer: '<img src=x onerror=alert(1)> <script>alert(2)</script> [1]', question: '<b>q</b>' }));
  assert.ok(!html.includes('<img'));
  assert.ok(!html.includes('<script>alert'));
  assert.ok(html.includes('&lt;img src=x onerror=alert(1)&gt;'));
  assert.ok(html.includes('&lt;b&gt;q&lt;/b&gt;'));
});

test('a hostile path or label cannot break out of the attribute', () => {
  const evil = answer({
    citations: [{ n: 1, label: '"><script>x()</script>', path: 'a" onclick="x()', start_line: 3, end_line: 4, kind: 'code', cited: true }],
  });
  const html = render(evil);
  assert.ok(!html.includes('"><script>x()'));
  assert.ok(!html.includes('" onclick="x()'));
});

test('CSP allows exactly one nonce-guarded script and no remote content', () => {
  const html = render(answer());
  assert.match(html, /script-src 'nonce-NONCE'/);
  assert.match(html, /default-src 'none'/);
  assert.equal((html.match(/<script/g) ?? []).length, 1);
  assert.match(html, /<script nonce="NONCE">/);
});

test('ungrounded answers carry a visible warning', () => {
  assert.match(render(answer({ grounded: false })), /do not match its sources/);
  assert.ok(!render(answer()).includes('do not match its sources'));
});

test('loading and error states', () => {
  assert.match(renderAskHtml({ question: 'q', loading: true }, 'N', 'c'), /Searching the codebase/);
  assert.match(renderAskHtml({ question: 'q', error: 'boom <b>' }, 'N', 'c'), /boom &lt;b&gt;/);
});