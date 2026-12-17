"""Ties the pieces together: one object holding the client, index and agent."""

from __future__ import annotations

import threading

from .agent import Agent, Answer
from .client import CodemapClient
from .embedders import Embedder
from .indexer import build_index
from .llm import LLM
from .retrieval import Hit, Index


class Service:
    def __init__(
        self,
        client: CodemapClient,
        embedder: Embedder | None = None,
        llm: LLM | None = None,
        max_files: int = 3000,
    ) -> None:
        self.client, self.embedder, self.llm, self.max_files = client, embedder, llm, max_files
        self._lock = threading.Lock()
        self._index: Index | None = None
        self._agent: Agent | None = None
        self._repo_map: dict = {}

    def index(self) -> dict:
        """(Re)build the index from the Go server. Safe to call from several threads."""
        with self._lock:
            idx, repo_map = build_index(
                self.client, self.embedder, max_files=self.max_files
            )
            self._index, self._repo_map = idx, repo_map
            self._agent = Agent(idx, repo_map, client=self.client, llm=self.llm)
        return self.status()

    def _ready(self) -> Agent:
        if self._agent is None:
            self.index()
        assert self._agent is not None
        return self._agent

    def search(self, query: str, k: int = 8, mode: str = "hybrid") -> list[Hit]:
        self._ready()
        assert self._index is not None
        return self._index.search(query, k=k, mode=mode)

    def ask(self, question: str) -> Answer:
        return self._ready().ask(question)

    def status(self) -> dict:
        idx = self._index
        return {
            "indexed": idx is not None,
            "chunks": len(idx.chunks) if idx else 0,
            "dense_retrieval": bool(idx and idx.has_dense),
            "llm_configured": self.llm is not None,
            "git_available": bool(self._repo_map.get("gitAvailable")),
        }