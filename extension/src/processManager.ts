import { spawn, type ChildProcess } from 'node:child_process';
import * as net from 'node:net';

/** Asks the OS for a free TCP port on localhost. */
export function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.once('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      const port = typeof addr === 'object' && addr ? addr.port : 0;
      srv.close(() => (port ? resolve(port) : reject(new Error('the OS gave no port'))));
    });
  });
}

export interface ProcessSpec {
  name: string; // "codemap engine", used in messages
  command: string;
  args: string[];
  cwd?: string;
  env?: NodeJS.ProcessEnv; // merged over process.env
  log: (line: string) => void;
  /** Shown when the command cannot be found. */
  notFoundHint?: string;
}

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/**
 * One child process we started and are responsible for stopping.
 * Knows how to wait until the service inside it answers, and notices if it
 * dies first (bad flag, port in use, binary missing) instead of waiting for a
 * timeout.
 */
export class ManagedProcess {
  private child?: ChildProcess;
  private failure?: string; // set once the process is gone
  private tail: string[] = [];
  private closed: Promise<void> = Promise.resolve();

  constructor(private readonly spec: ProcessSpec) {}

  get alive(): boolean {
    return this.child !== undefined && this.failure === undefined;
  }

  start(): void {
    const { command, args, cwd, env, log, name } = this.spec;
    log(`$ ${[command, ...args].join(' ')}`);
    const child = spawn(command, args, {
      cwd,
      env: { ...process.env, ...env },
      stdio: ['ignore', 'pipe', 'pipe'],
      windowsHide: true,
    });
    this.child = child;

    this.closed = new Promise<void>((resolve) => {
      child.once('close', resolve);
      child.once('error', () => resolve());
    });

    const onData = (chunk: Buffer) => {
      for (const line of chunk.toString('utf8').split(/\r?\n/)) {
        if (line.trim() === '') {
          continue;
        }
        log(`[${name}] ${line}`);
        this.tail.push(line);
        if (this.tail.length > 15) {
          this.tail.shift();
        }
      }
    };
    child.stdout?.on('data', onData);
    child.stderr?.on('data', onData);

    child.once('error', (err: NodeJS.ErrnoException) => {
      this.failure =
        err.code === 'ENOENT'
          ? `cannot run "${command}": not found. ${this.spec.notFoundHint ?? ''}`.trim()
          : `cannot run "${command}": ${err.message}`;
    });
    child.once('exit', (code, signal) => {
      this.failure ??= `${name} stopped unexpectedly (${signal ?? `exit code ${code}`})`;
    });
  }

  /**
   * Resolves when `check` returns true. Rejects with a useful message if the
   * process dies first or `timeoutMs` passes.
   */
  async waitUntilHealthy(check: () => Promise<boolean>, timeoutMs = 20_000, intervalMs = 150): Promise<void> {
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      if (this.failure !== undefined) {
        throw new Error(this.describeFailure());
      }
      try {
        if (await check()) {
          return;
        }
      } catch {
        // not up yet
      }
      if (Date.now() > deadline) {
        throw new Error(
          `${this.spec.name} did not answer within ${Math.round(timeoutMs / 1000)}s.${this.lastOutput()}`,
        );
      }
      await sleep(intervalMs);
    }
  }

  async stop(graceMs = 2_000): Promise<void> {
    const child = this.child;
    if (!child || this.failure !== undefined) {
      return;
    }
    this.failure = 'stopped'; // so a late 'exit' event is not reported as a crash
    child.kill();
    const timer = sleep(graceMs).then(() => child.kill('SIGKILL'));
    await Promise.race([this.closed, timer]);
  }

  private describeFailure(): string {
    return `${this.failure}.${this.lastOutput()}`;
  }

  private lastOutput(): string {
    return this.tail.length > 0 ? `\nLast output:\n${this.tail.slice(-6).join('\n')}` : '';
  }
}