// Shapes of the JSON the two services send. They mirror:
//   Go:     internal/model.RepoMap (GET /api/map)
//   Python: codemap_ai.agent.Answer (POST /ask)
// Go marshals a nil slice or map as `null`, so anything that could be empty is `| null`.

export interface FileInfo {
  path: string; // slash-separated, relative to the repo root
  language: string;
  lines: number;
  size: number;
}

export interface Edge {
  from: string; // module (folder) that imports...
  to: string; // ...this module
  weight: number;
}

export interface Graph {
  nodes: string[] | null;
  edges: Edge[] | null;
  external: Record<string, number> | null;
}

export interface NodeScore {
  name: string;
  fanIn: number;
  imports: number;
}

export interface Hotspot {
  path: string;
  language: string;
  lines: number;
  commits: number;
  churn: number;
  authors: number;
  lastModified: string;
  score: number;
}

export interface Contributor {
  name: string;
  changes: number;
  files: number;
}

export interface RepoMap {
  root: string;
  generatedAt: string;
  files: FileInfo[] | null;
  totalLines: number;
  byLanguage: Record<string, number> | null;
  graph: Graph | null;
  mostImported: NodeScore[] | null;
  entryPoints: string[] | null;
  gitAvailable: boolean;
  gitError?: string;
  commits: number;
  hotspots: Hotspot[] | null;
  contributors: Contributor[] | null;
}

export interface Citation {
  n: number;
  label: string;
  path: string;
  start_line: number;
  end_line: number;
  kind: 'code' | 'module' | 'overview' | 'tool' | string;
  cited: boolean;
}

export interface Answer {
  question: string;
  answer: string;
  mode: 'tool' | 'rag' | 'abstain' | string;
  grounded: boolean;
  citations: Citation[];
  trace: Array<Record<string, unknown>>;
}

export interface AiStatus {
  indexed: boolean;
  chunks: number;
  dense_retrieval: boolean;
  llm_configured: boolean;
  git_available: boolean;
}