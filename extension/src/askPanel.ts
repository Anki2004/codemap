import { randomBytes } from 'node:crypto';
import * as vscode from 'vscode';
import { renderAskHtml, type AskView } from './askHtml';

/** One reusable side panel that shows the latest question and its answer. */
export class AskPanel implements vscode.Disposable {
  private panel?: vscode.WebviewPanel;

  /** `onOpen` is called when the user clicks a citation. */
  constructor(private readonly onOpen: (path: string, line?: number) => void) {}

  show(view: AskView): void {
    if (!this.panel) {
      this.panel = vscode.window.createWebviewPanel(
        'codemap.ask',
        'Ask the codebase',
        { viewColumn: vscode.ViewColumn.Beside, preserveFocus: true },
        { enableScripts: true },
      );
      this.panel.onDidDispose(() => {
        this.panel = undefined;
      });
      this.panel.webview.onDidReceiveMessage((msg: unknown) => {
        const m = msg as { type?: unknown; path?: unknown; line?: unknown };
        if (m && m.type === 'open' && typeof m.path === 'string') {
          this.onOpen(m.path, typeof m.line === 'number' ? m.line : undefined);
        }
      });
    }
    this.panel.title = 'Ask: ' + view.question.slice(0, 30);
    const nonce = randomBytes(16).toString('base64');
    this.panel.webview.html = renderAskHtml(view, nonce, this.panel.webview.cspSource);
    this.panel.reveal(undefined, true);
  }

  dispose(): void {
    this.panel?.dispose();
  }
}