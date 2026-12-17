"""Measure retrieval quality and routing accuracy against a running `codemap serve`.

    # terminal 1: serve the repository whose golden questions you wrote
    codemap serve --port 8765 --ext go --token secret .

    # terminal 2 (from the ai/ folder)
    python -m evals.run_eval --url http://127.0.0.1:8765 --token secret
    python -m evals.run_eval --url ... --embedder st:sentence-transformers/all-MiniLM-L6-v2

Metrics (retrieval is judged on code chunks only, at file level):
    hit@k  fraction of questions where an expected file is in the top k distinct files
    MRR    mean of 1 / (rank of the first expected file)
"""

from __future__ import annotations

import argparse
import json
import os
from pathlib import Path

from codemap_ai.agent import Agent
from codemap_ai.client import CodemapClient
from codemap_ai.embedders import make_embedder
from codemap_ai.indexer import build_index
from codemap_ai.retrieval import Index

HERE = Path(__file__).parent


def load(name: str) -> list[dict]:
    lines = (HERE / name).read_text(encoding="utf-8").splitlines()
    return [json.loads(ln) for ln in lines if ln.strip()]


def file_rank(index: Index, question: str, expected: set[str], mode: str, depth: int = 30) -> tuple[int | None, list[str]]:
    """Rank (1-based) of the first expected file among distinct files, plus the top files."""
    seen: list[str] = []
    for h in index.search(question, k=depth * 3, mode=mode, kinds={"code"}):
        if h.chunk.path not in seen:
            seen.append(h.chunk.path)
    for i, path in enumerate(seen, 1):
        if path in expected:
            return i, seen[:5]
    return None, seen[:5]


def eval_retrieval(index: Index, golden: list[dict], mode: str) -> tuple[dict, list]:
    ranks = []
    misses = []
    for item in golden:
        rank, top = file_rank(index, item["q"], set(item["expect"]), mode)
        ranks.append(rank)
        if rank is None or rank > 1:
            misses.append((item["q"], item["expect"], rank, top))
    n = len(golden)
    result = {
        "mode": mode,
        "hit@1": sum(1 for r in ranks if r == 1) / n,
        "hit@3": sum(1 for r in ranks if r is not None and r <= 3) / n,
        "hit@5": sum(1 for r in ranks if r is not None and r <= 5) / n,
        "mrr": sum(1 / r for r in ranks if r) / n,
    }
    return result, misses


def eval_routing(agent: Agent, golden: list[dict]) -> tuple[int, list[tuple[str, str, str]]]:
    wrong = []
    for item in golden:
        got = agent.ask(item["q"]).trace[0]["intent"]
        if got != item["intent"]:
            wrong.append((item["q"], item["intent"], got))
    return len(golden) - len(wrong), wrong


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--url", default=os.environ.get("CODEMAP_URL", "http://127.0.0.1:8765"))
    ap.add_argument("--token", default=os.environ.get("CODEMAP_TOKEN"))
    ap.add_argument("--embedder", default=os.environ.get("CODEMAP_EMBEDDER", "none"))
    ap.add_argument("--misses", action="store_true", help="list questions where the right file was not first")
    args = ap.parse_args()

    client = CodemapClient(args.url, token=args.token)
    embedder = make_embedder(args.embedder)
    index, repo_map = build_index(client, embedder)
    print(f"indexed {len(index.chunks)} chunks from {len(repo_map['files'])} files (dense: {index.has_dense})")

    golden = load("golden_retrieval.jsonl")
    modes = ["bm25"] + (["hybrid"] if index.has_dense else [])
    print(f"\nretrieval: {len(golden)} questions")
    print(f"  {'mode':<8} {'hit@1':>6} {'hit@3':>6} {'hit@5':>6} {'MRR':>6}")
    all_misses = {}
    for mode in modes:
        r, misses = eval_retrieval(index, golden, mode)
        all_misses[mode] = misses
        print(f"  {r['mode']:<8} {r['hit@1']:6.2f} {r['hit@3']:6.2f} {r['hit@5']:6.2f} {r['mrr']:6.2f}")
    if args.misses:
        for mode, misses in all_misses.items():
            print(f"\nnot ranked first ({mode}): {len(misses)}")
            for q, exp, rank, top in misses:
                print(f"  - {q}\n      expected {exp[0]} | rank {rank} | top: {', '.join(top[:3])}")

    routing = load("golden_routing.jsonl")
    agent = Agent(index, repo_map, client=client, llm=None)
    correct, wrong = eval_routing(agent, routing)
    print(f"\nrouting: {correct}/{len(routing)} correct")
    for q, want, got in wrong:
        print(f"  - {q!r}: expected {want}, got {got}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())