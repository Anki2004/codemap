import type { AiStatus, Answer, RepoMap } from './types';

/** An HTTP response that was not 2xx. `message` is the server's own error text when it sent one. */
export class HttpError extends Error {
  constructor(
    public readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = 'HttpError';
  }
}

interface RequestOptions {
  method?: 'GET' | 'POST';
  body?: unknown;
  token?: string;
  timeoutMs?: number;
}

async function request<T>(baseUrl: string, endpoint: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (opts.token) {
    headers.Authorization = `Bearer ${opts.token}`;
  }
  let body: string | undefined;
  if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(opts.body);
  }

  let res: Response;
  try {
    res = await fetch(new URL(endpoint, baseUrl), {
      method: opts.method ?? 'GET',
      headers,
      body,
      signal: AbortSignal.timeout(opts.timeoutMs ?? 30_000),
    });
  } catch (err) {
    const reason = err instanceof Error ? err.message : String(err);
    throw new Error(`cannot reach ${baseUrl} (${reason})`);
  }

  const text = await res.text();
  if (!res.ok) {
    throw new HttpError(res.status, errorText(text) || res.statusText);
  }
  try {
    return JSON.parse(text) as T;
  } catch {
    throw new Error(`${baseUrl}${endpoint} returned something that is not JSON`);
  }
}

/** Go sends {"error": "..."}; FastAPI sends {"detail": "..."}. */
function errorText(body: string): string {
  try {
    const j = JSON.parse(body) as { error?: unknown; detail?: unknown };
    const msg = j.error ?? j.detail;
    if (typeof msg === 'string') {
      return msg;
    }
    if (msg !== undefined) {
      return JSON.stringify(msg);
    }
  } catch {
    // not JSON: fall through to the raw text
  }
  return body.trim().slice(0, 300);
}

/** Client for `codemap serve` (the Go engine). */
export class CodemapApi {
  constructor(
    readonly baseUrl: string,
    private readonly token?: string,
  ) {}

  /** /api/health needs no token. */
  async health(): Promise<boolean> {
    const r = await request<{ status?: string }>(this.baseUrl, '/api/health', { timeoutMs: 2_000 });
    return r.status === 'ok';
  }

  map(refresh = false): Promise<RepoMap> {
    return request<RepoMap>(this.baseUrl, refresh ? '/api/map?refresh=1' : '/api/map', {
      token: this.token,
      timeoutMs: 120_000, // a big repo takes a while to scan
    });
  }
}

/** Client for the Python "ask the codebase" service. */
export class AiApi {
  constructor(
    readonly baseUrl: string,
    private readonly token?: string,
  ) {}

  async health(): Promise<boolean> {
    const r = await request<{ status?: string }>(this.baseUrl, '/health', { timeoutMs: 2_000 });
    return r.status === 'ok';
  }

  status(): Promise<AiStatus> {
    return request<AiStatus>(this.baseUrl, '/status', { token: this.token });
  }

  /** (Re)build the search index. The first call on a big repo can take a while. */
  index(): Promise<AiStatus> {
    return request<AiStatus>(this.baseUrl, '/index', {
      method: 'POST',
      token: this.token,
      timeoutMs: 300_000,
    });
  }

  ask(question: string): Promise<Answer> {
    return request<Answer>(this.baseUrl, '/ask', {
      method: 'POST',
      body: { question },
      token: this.token,
      timeoutMs: 180_000, // a local model can be slow
    });
  }
}