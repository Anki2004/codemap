import assert from 'node:assert/strict';
import * as http from 'node:http';
import { test } from 'node:test';
import { freePort, ManagedProcess } from '../src/processManager';

const node = process.execPath;
const quiet = () => undefined;

// A tiny server that answers /health, written as a one-liner for `node -e`.
const serverScript = (port: number) =>
  `require('http').createServer((q,r)=>{r.end('ok')}).listen(${port},'127.0.0.1');console.log('listening')`;

const probe = (port: number) => () =>
  new Promise<boolean>((resolve, reject) => {
    http.get({ host: '127.0.0.1', port, path: '/', timeout: 500 }, (res) => {
      res.resume();
      resolve(res.statusCode === 200);
    }).on('error', reject);
  });

test('freePort returns a usable port', async () => {
  const p = await freePort();
  assert.ok(p > 0 && p < 65536);
});

test('start, wait until healthy, stop', async () => {
  const port = await freePort();
  const lines: string[] = [];
  const p = new ManagedProcess({ name: 'srv', command: node, args: ['-e', serverScript(port)], log: (l) => lines.push(l) });
  p.start();
  await p.waitUntilHealthy(probe(port), 10_000, 50);
  assert.ok(p.alive);
  await p.stop();
  assert.ok(!p.alive);
  await assert.rejects(probe(port)()); // port is closed again
  assert.ok(lines.some((l) => l.includes('listening')));
});

test('a process that dies at once is reported immediately, with its output', async () => {
  const p = new ManagedProcess({
    name: 'bad',
    command: node,
    args: ['-e', "console.error('address already in use'); process.exit(3)"],
    log: quiet,
  });
  p.start();
  const t0 = Date.now();
  await assert.rejects(p.waitUntilHealthy(async () => false, 30_000, 50), (e: Error) => {
    assert.match(e.message, /exit code 3/);
    assert.match(e.message, /address already in use/);
    return true;
  });
  assert.ok(Date.now() - t0 < 5_000, 'did not wait for the timeout');
});

test('a missing binary explains how to fix it', async () => {
  const p = new ManagedProcess({
    name: 'x',
    command: 'definitely-not-a-real-binary-xyz',
    args: [],
    log: quiet,
    notFoundHint: 'Set codemap.binaryPath.',
  });
  p.start();
  await assert.rejects(p.waitUntilHealthy(async () => false, 5_000, 50), /not found\. Set codemap\.binaryPath\./);
});

test('times out with the last output when it never becomes healthy', async () => {
  const p = new ManagedProcess({
    name: 'slow',
    command: node,
    args: ['-e', "console.log('starting up'); setInterval(()=>{}, 1000)"],
    log: quiet,
  });
  p.start();
  // 3 s, not less: on Windows, starting node alone can take a few hundred ms, and the
  // child must have printed its line before the timeout fires.
  await assert.rejects(p.waitUntilHealthy(async () => false, 3_000, 50), /did not answer within 3s.*starting up/s);
  await p.stop();
});

test('stop is safe to call twice and before start', async () => {
  const never = new ManagedProcess({ name: 'n', command: node, args: [], log: quiet });
  await never.stop();
  const p = new ManagedProcess({ name: 'p', command: node, args: ['-e', 'setInterval(()=>{},1000)'], log: quiet });
  p.start();
  await p.stop();
  await p.stop();
});