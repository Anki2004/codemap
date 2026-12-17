"""A small BM25 implementation with a code-aware tokenizer.

Why BM25 first: questions about code usually contain exact identifiers
("CountLines", "ReadHeaderTimeout") that lexical search matches perfectly
and embedding models often blur. Dense embeddings are an optional second
signal (see retrieval.py).
"""

from __future__ import annotations

import math
import re
from collections import Counter, defaultdict

_WORD = re.compile(r"[A-Za-z_][A-Za-z0-9_]*|\d+")
_CAMEL_1 = re.compile(r"([a-z0-9])([A-Z])")
_CAMEL_2 = re.compile(r"([A-Z]+)([A-Z][a-z])")

# Natural-language filler only. Words like "for"/"if" are NOT removed: IDF
# already down-weights them and they can be meaningful in code.
STOPWORDS = frozenset(
    """a an the of to in on at by is are was were be been it its this that these those
    how what where which who why when does do did can could should would will
    and or not with from into about me my i we you your there here
    explain show tell find get make work works working code used use using""".split()
)


def _subtokens(ident: str) -> list[str]:
    spaced = _CAMEL_2.sub(r"\1 \2", _CAMEL_1.sub(r"\1 \2", ident))
    parts: list[str] = []
    for piece in spaced.replace("_", " ").split():
        parts.append(piece.lower())
    return parts


def tokenize(text: str) -> list[str]:
    """Lowercased tokens. `CountLines` -> ['countlines', 'count', 'lines'];
    `read_file` -> ['read_file', 'read', 'file']."""
    tokens: list[str] = []
    for ident in _WORD.findall(text):
        full = ident.lower()
        subs = _subtokens(ident)
        if len(subs) > 1:
            tokens.append(full)
        for s in subs:
            tokens.append(s)
    return [t for t in tokens if len(t) > 1 and t not in STOPWORDS]


class BM25:
    def __init__(self, docs: list[list[str]], k1: float = 1.5, b: float = 0.75) -> None:
        self.k1, self.b = k1, b
        self.n = len(docs)
        self.doc_len = [len(d) for d in docs]
        self.avgdl = (sum(self.doc_len) / self.n) if self.n else 0.0
        self._postings: dict[str, list[tuple[int, int]]] = defaultdict(list)
        for i, doc in enumerate(docs):
            for term, tf in Counter(doc).items():
                self._postings[term].append((i, tf))
        self._idf = {
            t: math.log(1 + (self.n - len(p) + 0.5) / (len(p) + 0.5))
            for t, p in self._postings.items()
        }

    def vocab(self) -> set[str]:
        return set(self._postings)

    def search(self, query_tokens: list[str], k: int = 10) -> list[tuple[int, float]]:
        """Top-k (doc_index, score), best first. Documents with no matching term are omitted."""
        scores: dict[int, float] = defaultdict(float)
        for term in set(query_tokens):
            idf = self._idf.get(term)
            if idf is None:
                continue
            for i, tf in self._postings[term]:
                norm = tf + self.k1 * (1 - self.b + self.b * self.doc_len[i] / (self.avgdl or 1.0))
                scores[i] += idf * tf * (self.k1 + 1) / norm
        ranked = sorted(scores.items(), key=lambda kv: (-kv[1], kv[0]))
        return ranked[:k]