"""Building the index from a running Go server."""

from __future__ import annotations

from concurrent.futures import ThreadPoolExecutor

from .chunking import Chunk, assign_ids, chunk_file, module_chunks
from .client import CodemapClient, CodemapError
from .embedders import Embedder
from .retrieval import Index

# Data files add noise to code search more than signal.
SKIP_LANGUAGES = frozenset({"JSON"})


def build_index(
    client: CodemapClient,
    embedder: Embedder | None = None,
    *,
    max_files: int = 3000,
    workers: int = 8,
) -> tuple[Index, dict]:
    """Fetch the repo map and every file's content, chunk, and index it.

    Returns (index, repo_map). File fetches run in parallel threads: they are
    I/O-bound HTTP calls to a local server.
    """
    repo_map = client.repo_map()
    files = [f for f in repo_map.get("files", []) if f["language"] not in SKIP_LANGUAGES]
    files = files[:max_files]  # the map lists biggest files first

    def fetch(f: dict) -> list[Chunk]:
        try:
            content = client.file(f["path"])["content"]
        except CodemapError:
            return []  # file vanished or became unreadable: skip it
        return chunk_file(f["path"], f["language"], content)

    chunks: list[Chunk] = []
    with ThreadPoolExecutor(max_workers=workers) as pool:
        for part in pool.map(fetch, files):  # map() keeps input order: deterministic ids
            chunks.extend(part)
    chunks.extend(module_chunks(repo_map))

    return Index(assign_ids(chunks), embedder), repo_map