import * as vscode from 'vscode';
import type { Node } from './nodes';

/** Turns pure `Node`s into sidebar rows. All the decisions live in nodes.ts. */
export class NodeProvider implements vscode.TreeDataProvider<Node> {
  private readonly changed = new vscode.EventEmitter<void>();
  readonly onDidChangeTreeData = this.changed.event;

  constructor(private readonly roots: () => Node[]) {}

  refresh(): void {
    this.changed.fire();
  }

  getTreeItem(n: Node): vscode.TreeItem {
    const item = new vscode.TreeItem(
      n.label,
      n.children && n.children.length > 0
        ? vscode.TreeItemCollapsibleState.Collapsed
        : vscode.TreeItemCollapsibleState.None,
    );
    item.id = n.id;
    item.description = n.description;
    item.tooltip = n.tooltip;
    if (n.icon) {
      item.iconPath = new vscode.ThemeIcon(n.icon);
    }
    if (n.open) {
      item.command = {
        command: 'codemap.openFile',
        title: 'Open',
        arguments: [n.open.path, n.open.line],
      };
    }
    return item;
  }

  getChildren(n?: Node): Node[] {
    return n ? (n.children ?? []) : this.roots();
  }
}