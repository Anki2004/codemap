"""The search index: BM25, optional dense vectors, and rank fusion."""

from __future__ import annotations

from collections import defaultdict
from dataclasses import dataclass, field

import numpy as np

from .bm25 import BM25, tokenize
from .chunking import Chunk, is_test_path
from .embedders import Embedder

RRF_K = 60  # standard constant for reciprocal rank fusion

# "How does X work?" almost always wants the implementation, not the tests that
# talk about the same words. Test files keep this fraction of their score unless
# the question itself is about tests.
TEST_PENALTY = 0.4
_TEST_WORDS = frozenset({"test", "tests", "testing", "spec", "fixture", "fixtures", "mock", "mocks"})


@dataclass
class Hit:
    chunk: Chunk
    score: float
    ranks: dict[str, int] = field(default_factory=dict)  # which retriever ranked it where


def _normalize(m: np.ndarray) -> np.ndarray:
    norms = np.linalg.norm(m, axis=1, keepdims=True)
    norms[norms == 0] = 1.0
    return m / norms


class Index:
    def __init__(self, chunks: list[Chunk], embedder: Embedder | None = None) -> None:
        self.chunks = chunks
        self.embedder = embedder
        self._tokens = [tokenize(c.indexed_text) for c in chunks]
        self.bm25 = BM25(self._tokens)
        self.vocab = self.bm25.vocab()
        self.module_chunk = {c.path: c for c in chunks if c.kind == "module"}
        self.overview = next((c for c in chunks if c.kind == "overview"), None)

        self._matrix: np.ndarray | None = None
        if embedder is not None and chunks:
            vecs = np.asarray(embedder.embed([c.indexed_text for c in chunks]), dtype=np.float32)
            self._matrix = _normalize(vecs)

    @property
    def has_dense(self) -> bool:
        return self._matrix is not None

    def tokens_of(self, chunk: Chunk) -> list[str]:
        return self._tokens[chunk.id]

    def search(
        self,
        query: str,
        k: int = 8,
        mode: str = "hybrid",
        kinds: set[str] | None = None,
        pool: int = 50,
    ) -> list[Hit]:
        """mode: "bm25", "dense", or "hybrid" (fuses both; BM25 only if there is no embedder)."""
        if not self.chunks:
            return []
        use_dense = mode in ("dense", "hybrid") and self.has_dense
        use_bm25 = mode in ("bm25", "hybrid") or not use_dense

        rankings: dict[str, list[tuple[int, float]]] = {}
        if use_bm25:
            rankings["bm25"] = self.bm25.search(tokenize(query), pool)
        if use_dense:
            rankings["dense"] = self._dense(query, pool)

        if len(rankings) == 1:
            (name, ranked), = rankings.items()
            hits = [Hit(self.chunks[i], s, {name: r}) for r, (i, s) in enumerate(ranked, 1)]
        else:
            fused: dict[int, float] = defaultdict(float)
            ranks: dict[int, dict[str, int]] = defaultdict(dict)
            for name, ranked in rankings.items():
                for r, (i, _) in enumerate(ranked, 1):
                    fused[i] += 1.0 / (RRF_K + r)
                    ranks[i][name] = r
            order = sorted(fused, key=lambda i: (-fused[i], i))
            hits = [Hit(self.chunks[i], fused[i], ranks[i]) for i in order]

        if not _TEST_WORDS & set(tokenize(query)):
            for h in hits:
                if h.chunk.kind == "code" and is_test_path(h.chunk.path):
                    h.score *= TEST_PENALTY
            hits.sort(key=lambda h: (-h.score, h.chunk.id))

        if kinds is not None:
            hits = [h for h in hits if h.chunk.kind in kinds]
        return hits[:k]

    def _dense(self, query: str, n: int) -> list[tuple[int, float]]:
        assert self._matrix is not None and self.embedder is not None
        q = _normalize(np.asarray(self.embedder.embed([query]), dtype=np.float32))[0]
        sims = self._matrix @ q
        top = np.argsort(-sims, kind="stable")[:n]
        return [(int(i), float(sims[i])) for i in top if sims[i] > 0]