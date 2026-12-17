"""Command line:

    python -m codemap_ai ask "how does the scanner count lines?"
    python -m codemap_ai search "gitignore matching" --mode bm25
    python -m codemap_ai serve --port 8000

Configuration (flags override environment variables):

    CODEMAP_URL        Go server address       (default http://127.0.0.1:8765)
    CODEMAP_TOKEN      its bearer token        (optional)
    CODEMAP_EMBEDDER   none | st:<model> | hash:<dim>   (default none = BM25 only)
    CODEMAP_LLM_MODEL  e.g. qwen2.5-coder:3b   (unset = return search results, no written answer)
    CODEMAP_LLM_BASE_URL, CODEMAP_LLM_API_KEY  OpenAI-compatible endpoint (default: local Ollama)
    CODEMAP_AI_TOKEN   bearer token for this service's own API (optional)
"""

from __future__ import annotations

import argparse
import json
import os
import sys

from .client import CodemapClient, CodemapError
from .embedders import make_embedder
from .llm import llm_from_env
from .service import Service


def _service(args: argparse.Namespace) -> Service:
    client = CodemapClient(args.url, token=args.token)
    return Service(client, embedder=make_embedder(args.embedder), llm=llm_from_env())


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(prog="codemap_ai", description="Ask questions about a codebase.")
    p.add_argument("--url", default=os.environ.get("CODEMAP_URL", "http://127.0.0.1:8765"))
    p.add_argument("--token", default=os.environ.get("CODEMAP_TOKEN"))
    p.add_argument("--embedder", default=os.environ.get("CODEMAP_EMBEDDER", "none"))
    sub = p.add_subparsers(dest="cmd", required=True)

    ask = sub.add_parser("ask", help="answer a question with citations")
    ask.add_argument("question")
    ask.add_argument("--trace", action="store_true", help="print the agent's steps")

    search = sub.add_parser("search", help="show retrieved chunks, no answer")
    search.add_argument("query")
    search.add_argument("-k", type=int, default=8)
    search.add_argument("--mode", choices=["bm25", "dense", "hybrid"], default="hybrid")

    serve = sub.add_parser("serve", help="run the HTTP API")
    serve.add_argument("--port", type=int, default=8000)

    args = p.parse_args(argv)

    try:
        svc = _service(args)
        if args.cmd == "ask":
            ans = svc.ask(args.question)
            print(ans.answer)
            if ans.citations:
                print("\nSources:")
                for c in ans.citations:
                    print(f"  [{c.n}]{'*' if c.cited else ' '} {c.label}")
            print(f"\n(mode={ans.mode}, grounded={ans.grounded})")
            if args.trace:
                print(json.dumps(ans.trace, indent=2))
        elif args.cmd == "search":
            for i, h in enumerate(svc.search(args.query, k=args.k, mode=args.mode), 1):
                print(f"{i:>2}. {h.score:8.3f}  {h.chunk.label}  {h.ranks}")
        elif args.cmd == "serve":
            import uvicorn

            from .api import create_app

            app = create_app(svc, token=os.environ.get("CODEMAP_AI_TOKEN") or None)
            # Bind to localhost only: the service can read the whole repository.
            uvicorn.run(app, host="127.0.0.1", port=args.port, log_level="info")
    except CodemapError as exc:
        print(f"error: {exc}\nIs `codemap serve` running at {args.url}?", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())