import assert from 'node:assert/strict';
import * as http from 'node:http';
import type { AddressInfo } from 'node:net';
import { after, before, test } from 'node:test';
import { AiApi, CodemapApi, HttpError } from '../src/api';

let server: http.Server;
let base: string;
const seen: { method?: string; url?: string; auth?: string; body?: string }[] = [];

before(async () => {
  server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (c) => (body += c));
    req.on('end', () => {
      seen.push({ method: req.method, url: req.url, auth: req.headers.authorization, body });
      const send = (code: number, obj: unknown) => {
        res.writeHead(code, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify(obj));
      };
      if (req.url === '/api/health' || req.url === '/health') return send(200, { status: 'ok' });
      if (req.headers.authorization !== 'Bearer secret') return send(401, { error: 'missing or invalid token' });
      if (req.url?.startsWith('/api/map')) return send(200, { root: '/r', files: null });
      if (req.url === '/ask') return send(200, { question: JSON.parse(body).question, answer: 'hi', mode: 'rag', grounded: true, citations: [], trace: [] });
      if (req.url === '/index') return send(502, { detail: 'engine down' }); // FastAPI error shape
      if (req.url === '/status') { res.writeHead(200); return res.end('<html>not json</html>'); }
      send(404, { error: 'nope' });
    });
  });
  await new Promise<void>((r) => server.listen(0, '127.0.0.1', r));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
after(() => server.close());

test('health needs no token', async () => {
  assert.equal(await new CodemapApi(base).health(), true);
  assert.equal(await new AiApi(base).health(), true);
});

test('map sends the bearer token and returns the JSON', async () => {
  const m = await new CodemapApi(base, 'secret').map();
  assert.equal(m.root, '/r');
  assert.equal(seen.at(-1)?.auth, 'Bearer secret');
  await new CodemapApi(base, 'secret').map(true);
  assert.equal(seen.at(-1)?.url, '/api/map?refresh=1');
});

test('401 becomes an HttpError carrying the server message', async () => {
  await assert.rejects(new CodemapApi(base, 'wrong').map(), (e: unknown) => {
    assert.ok(e instanceof HttpError);
    assert.equal(e.status, 401);
    assert.equal(e.message, 'missing or invalid token');
    return true;
  });
});

test('ask posts the question as JSON', async () => {
  const a = await new AiApi(base, 'secret').ask('how does X work?');
  assert.equal(a.question, 'how does X work?');
  assert.equal(seen.at(-1)?.method, 'POST');
  assert.deepEqual(JSON.parse(seen.at(-1)?.body ?? ''), { question: 'how does X work?' });
});

test("FastAPI's {detail} error shape is understood", async () => {
  await assert.rejects(new AiApi(base, 'secret').index(), /engine down/);
});

test('a non-JSON success response is a clear error, not a crash', async () => {
  await assert.rejects(new AiApi(base, 'secret').status(), /not JSON/);
});

test('an unreachable server says where it tried', async () => {
  await assert.rejects(new CodemapApi('http://127.0.0.1:1').health(), /cannot reach http:\/\/127\.0\.0\.1:1/);
});