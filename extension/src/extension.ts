import { randomBytes } from 'node:crypto';
import * as vscode from 'vscode';
import { AiApi, CodemapApi } from './api';
import { AskPanel } from './askPanel';
import { hotspotNodes, moduleNodes, startNodes, type Node } from './nodes';
import { safeRelativePath } from './paths';
import { freePort, ManagedProcess } from './processManager';
import type { RepoMap } from './types';
import { NodeProvider } from './views';

let app: App | undefined;

export function activate(ctx: vscode.ExtensionContext): void {
  app = new App();
  ctx.subscriptions.push(app);
  app.register(ctx);
  if (vscode.workspace.getConfiguration('codemap').get<boolean>('autostart', true)) {
    void app.start();
  }
}

export async function deactivate(): Promise<void> {
  await app?.stop();
}

/** Everything the extension owns: two child processes, two API clients, the views. */
class App implements vscode.Disposable {
  private readonly log = vscode.window.createOutputChannel('codemap');
  private readonly statusBar = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 0);
  private readonly panel = new AskPanel((p, line) => void this.openFile(p, line));

  private map?: RepoMap;
  private error?: string;
  private loading = false;
  private aiNote = 'codemap is not running';

  private go?: ManagedProcess;
  private ai?: ManagedProcess;
  private aiApi?: AiApi;
  private goApi?: CodemapApi;
  private starting?: Promise<void>;

  private readonly providers: NodeProvider[];

  constructor() {
    this.statusBar.command = 'codemap.showLog';
    this.statusBar.show();
    this.providers = [
      new NodeProvider(() => this.rows(startNodes)),
      new NodeProvider(() => this.rows(hotspotNodes)),
      new NodeProvider(() => this.rows(moduleNodes)),
    ];
    this.updateStatus();
  }

  register(ctx: vscode.ExtensionContext): void {
    const ids = ['codemap.start', 'codemap.hotspots', 'codemap.modules'];
    ids.forEach((id, i) => ctx.subscriptions.push(vscode.window.registerTreeDataProvider(id, this.providers[i])));
    const cmd = (id: string, fn: (...a: never[]) => unknown) =>
      ctx.subscriptions.push(vscode.commands.registerCommand(id, fn));

    cmd('codemap.start', () => this.start());
    cmd('codemap.stop', async () => {
      await this.stop();
      this.map = undefined;
      this.refreshViews();
    });
    cmd('codemap.refresh', () => this.refresh());
    cmd('codemap.ask', () => this.ask());
    cmd('codemap.showLog', () => this.log.show(true));
    cmd('codemap.openFile', ((p: string, line?: number) => this.openFile(p, line)) as (...a: never[]) => unknown);
  }

  // ---- lifecycle ----------------------------------------------------------

  start(): Promise<void> {
    this.starting ??= this.doStart().finally(() => {
      this.starting = undefined;
    });
    return this.starting;
  }

  private async doStart(): Promise<void> {
    const folder = vscode.workspace.workspaceFolders?.[0];
    if (!folder) {
      void vscode.window.showInformationMessage('codemap: open a folder first.');
      return;
    }
    await this.stop();
    this.error = undefined;
    this.loading = true;
    this.updateStatus();
    this.refreshViews();

    const cfg = vscode.workspace.getConfiguration('codemap');
    try {
      const port = cfg.get<number>('port') || (await freePort());
      const token = randomBytes(16).toString('hex');
      const exts = cfg
        .get<string[]>('extensions', ['go', 'py', 'ts', 'js'])
        .map((e) => e.replace(/^\./, ''))
        .filter(Boolean);

      const args = ['serve', '--port', String(port), '--token', token];
      if (exts.length > 0) {
        args.push('--ext', exts.join(','));
      }
      args.push(folder.uri.fsPath); // positional argument last: Go's flag package stops at the first one

      const goUrl = `http://127.0.0.1:${port}`;
      this.go = new ManagedProcess({
        name: 'codemap engine',
        command: cfg.get<string>('binaryPath', 'codemap') || 'codemap',
        args,
        log: (l) => this.log.appendLine(l),
        notFoundHint: 'Build it with `go install ./cmd/codemap`, or set codemap.binaryPath to its full path.',
      });
      this.go.start();
      this.goApi = new CodemapApi(goUrl, token);
      await this.go.waitUntilHealthy(() => this.goApi!.health());

      await vscode.window.withProgress(
        { location: vscode.ProgressLocation.Window, title: 'codemap: scanning' },
        async () => {
          this.map = await this.goApi!.map();
        },
      );
      this.loading = false;
      this.updateStatus();
      this.refreshViews();

      // The Python service is optional and slow to start: do not hold the sidebar back for it.
      void this.startAi(goUrl, token).catch((err: unknown) => {
        this.aiNote = errText(err);
        this.log.appendLine(`[ask] ${this.aiNote}`);
        this.updateStatus();
      });
    } catch (err) {
      this.loading = false;
      this.error = errText(err);
      this.log.appendLine(`[error] ${this.error}`);
      await this.stop();
      this.updateStatus();
      this.refreshViews();
      void vscode.window
        .showErrorMessage(`codemap could not start: ${this.error.split('\n')[0]}`, 'Show log')
        .then((pick) => pick && this.log.show(true));
    }
  }

  private async startAi(goUrl: string, goToken: string): Promise<void> {
    const cfg = vscode.workspace.getConfiguration('codemap');
    if (!cfg.get<boolean>('ai.enabled', true)) {
      this.aiNote = 'turned off in settings (codemap.ai.enabled)';
      this.updateStatus();
      return;
    }

    const url = cfg.get<string>('ai.url', '').trim();
    if (url) {
      this.aiNote = `waiting for ${url}`;
      const api = new AiApi(url, cfg.get<string>('ai.token', '') || undefined);
      await retry(() => api.health(), 10_000);
      this.aiApi = api;
    } else {
      const dir = cfg.get<string>('ai.directory', '').trim();
      if (!dir) {
        this.aiNote = 'set codemap.ai.directory (the ai folder) or codemap.ai.url';
        this.updateStatus();
        return;
      }
      this.aiNote = 'the AI service is still starting';
      this.updateStatus();

      const port = await freePort();
      const aiToken = randomBytes(16).toString('hex');
      const env: NodeJS.ProcessEnv = { CODEMAP_URL: goUrl, CODEMAP_TOKEN: goToken, CODEMAP_AI_TOKEN: aiToken };
      const embedder = cfg.get<string>('ai.embedder', '').trim();
      const model = cfg.get<string>('ai.llmModel', '').trim();
      if (embedder) {
        env.CODEMAP_EMBEDDER = embedder;
      }
      if (model) {
        env.CODEMAP_LLM_MODEL = model;
      }

      this.ai = new ManagedProcess({
        name: 'codemap AI',
        command: cfg.get<string>('ai.python', 'python') || 'python',
        args: ['-m', 'codemap_ai', 'serve', '--port', String(port)],
        cwd: dir,
        env,
        log: (l) => this.log.appendLine(l),
        notFoundHint: 'Set codemap.ai.python to a Python that has the ai/ requirements installed.',
      });
      this.ai.start();
      const api = new AiApi(`http://127.0.0.1:${port}`, aiToken);
      await this.ai.waitUntilHealthy(() => api.health(), 60_000); // Python + imports are slow to start
      this.aiApi = api;
    }

    this.aiNote = 'ready';
    this.updateStatus();
    // Build the search index now so the first question is not slow. Not awaited.
    void this.aiApi.index().catch((err: unknown) => this.log.appendLine(`[ask] index failed: ${errText(err)}`));
  }

  async stop(): Promise<void> {
    const procs = [this.ai, this.go];
    this.ai = this.go = undefined;
    this.aiApi = this.goApi = undefined;
    this.aiNote = 'codemap is not running';
    await Promise.all(procs.map((p) => p?.stop()));
    this.updateStatus();
  }

  dispose(): void {
    void this.stop();
    this.panel.dispose();
    this.statusBar.dispose();
    this.log.dispose();
  }

  // ---- commands -----------------------------------------------------------

  private async refresh(): Promise<void> {
    if (!this.goApi) {
      return this.start();
    }
    try {
      this.map = await this.goApi.map(true);
      this.error = undefined;
      this.refreshViews();
      void this.aiApi?.index().catch((err: unknown) => this.log.appendLine(`[ask] index failed: ${errText(err)}`));
    } catch (err) {
      void vscode.window.showErrorMessage(`codemap: refresh failed: ${errText(err)}`);
    }
  }

  private async ask(): Promise<void> {
    if (!this.aiApi) {
      const pick = await vscode.window.showWarningMessage(`Ask the codebase is not ready: ${this.aiNote}.`, 'Open settings');
      if (pick) {
        void vscode.commands.executeCommand('workbench.action.openSettings', 'codemap.ai');
      }
      return;
    }
    const question = (
      await vscode.window.showInputBox({
        prompt: 'Ask the codebase',
        placeHolder: 'How does routing work?  Who should I ask about the scanner?  Where do I start?',
        ignoreFocusOut: true,
      })
    )?.trim();
    if (!question) {
      return;
    }
    this.panel.show({ question, loading: true });
    try {
      this.panel.show({ question, answer: await this.aiApi.ask(question) });
    } catch (err) {
      this.panel.show({ question, error: errText(err) });
    }
  }

  async openFile(rel: string, line?: number): Promise<void> {
    const folder = vscode.workspace.workspaceFolders?.[0];
    const safe = safeRelativePath(rel);
    if (!folder || !safe) {
      this.log.appendLine(`[open] refused path: ${rel}`);
      return;
    }
    try {
      const doc = await vscode.workspace.openTextDocument(vscode.Uri.joinPath(folder.uri, ...safe.split('/')));
      const editor = await vscode.window.showTextDocument(doc, { preview: true });
      if (line && line > 0) {
        const pos = new vscode.Position(Math.min(line - 1, doc.lineCount - 1), 0);
        editor.selection = new vscode.Selection(pos, pos);
        editor.revealRange(new vscode.Range(pos, pos), vscode.TextEditorRevealType.InCenter);
      }
    } catch (err) {
      void vscode.window.showWarningMessage(`codemap: cannot open ${safe}: ${errText(err)}`);
    }
  }

  // ---- state to screen ----------------------------------------------------

  private rows(build: (m: RepoMap) => Node[]): Node[] {
    if (this.error) {
      return [{ id: 'error', label: 'codemap could not start', description: this.error.split('\n')[0], tooltip: this.error, icon: 'error' }];
    }
    if (this.loading) {
      return [{ id: 'loading', label: 'Scanning…', icon: 'sync' }];
    }
    return this.map ? build(this.map) : [];
  }

  private refreshViews(): void {
    void vscode.commands.executeCommand('setContext', 'codemap.running', this.map !== undefined);
    this.providers.forEach((p) => p.refresh());
  }

  private updateStatus(): void {
    const sb = this.statusBar;
    if (this.error) {
      sb.text = '$(warning) codemap';
      sb.tooltip = `codemap: ${this.error}\nClick for the log.`;
    } else if (this.loading) {
      sb.text = '$(sync~spin) codemap';
      sb.tooltip = 'codemap: scanning…';
    } else if (this.map) {
      sb.text = '$(map) codemap';
      sb.tooltip = `codemap: ${this.map.files?.length ?? 0} files mapped\nAsk the codebase: ${this.aiNote}\nClick for the log.`;
    } else {
      sb.text = '$(circle-slash) codemap';
      sb.tooltip = 'codemap is not running. Click for the log.';
    }
  }
}

function errText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

async function retry(fn: () => Promise<boolean>, timeoutMs: number): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let last: unknown;
  while (Date.now() < deadline) {
    try {
      if (await fn()) {
        return;
      }
    } catch (err) {
      last = err;
    }
    await new Promise((r) => setTimeout(r, 300));
  }
  throw last instanceof Error ? last : new Error('service did not answer');
}