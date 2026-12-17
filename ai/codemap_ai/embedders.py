"""Optional dense embeddings. The system works without any (BM25 only).

Spec strings for `make_embedder`:

    ""  | "none"              no dense retrieval (default)
    "st:<model name>"         sentence-transformers, e.g. st:sentence-transformers/all-MiniLM-L6-v2
                              (~90 MB, fine on a laptop with 6 GB RAM)
    "hash:<dim>"              feature hashing: no model, no download. Mostly lexical,
                              so it adds little over BM25; handy for tests and demos.
"""

from __future__ import annotations

import hashlib
from typing import Protocol

import numpy as np

from .bm25 import tokenize


class Embedder(Protocol):
    def embed(self, texts: list[str]) -> np.ndarray:
        """Return an array of shape (len(texts), dim)."""
        ...


class HashingEmbedder:
    def __init__(self, dim: int = 512) -> None:
        self.dim = dim

    def embed(self, texts: list[str]) -> np.ndarray:
        out = np.zeros((len(texts), self.dim), dtype=np.float32)
        for row, text in enumerate(texts):
            for tok in tokenize(text):
                h = int.from_bytes(hashlib.md5(tok.encode()).digest()[:8], "little")
                sign = 1.0 if (h >> 63) & 1 == 0 else -1.0
                out[row, h % self.dim] += sign
        return out


class SentenceTransformerEmbedder:
    def __init__(self, model_name: str) -> None:
        try:
            from sentence_transformers import SentenceTransformer
        except ImportError as exc:  # pragma: no cover - depends on optional install
            raise RuntimeError(
                "sentence-transformers is not installed: pip install -r requirements-st.txt"
            ) from exc
        self._model = SentenceTransformer(model_name)

    def embed(self, texts: list[str]) -> np.ndarray:  # pragma: no cover - needs model download
        return np.asarray(
            self._model.encode(texts, batch_size=32, show_progress_bar=False),
            dtype=np.float32,
        )


def make_embedder(spec: str | None) -> Embedder | None:
    spec = (spec or "").strip()
    if spec in ("", "none"):
        return None
    kind, _, arg = spec.partition(":")
    if kind == "hash":
        return HashingEmbedder(int(arg) if arg else 512)
    if kind == "st":
        return SentenceTransformerEmbedder(arg or "sentence-transformers/all-MiniLM-L6-v2")
    raise ValueError(f"unknown embedder spec {spec!r}")