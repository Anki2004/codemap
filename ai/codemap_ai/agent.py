"""The question-answering agent.

    question
       |
    route ──> structured question (owners, hotspots, entry points, dependencies, overview)?
       |          yes: answer from the Go engine's data. No retrieval, no LLM, no hallucination.
       no
       v
    retrieve (BM25 [+ dense]) ──> grade ──ok──> add graph context ──> generate ──> check citations
                                    |
                                  not ok ──> rewrite ──> retrieve again ──> grade ──not ok──> ABSTAIN

Every step is recorded in `Answer.trace` so you can see (and evaluate) what the agent did.
"""

from __future__ import annotations

import posixpath
import re
from collections import defaultdict
from dataclasses import dataclass, field

from .bm25 import tokenize
from .chunking import Chunk, is_boundary
from .client import CodemapClient, CodemapError
from .llm import LLM, LLMError
from .retrieval import Hit, Index

# ---- result types -----------------------------------------------------------


@dataclass
class Citation:
    n: int
    label: str  # "internal/scanner/scanner.go:120-170", "module internal/graph", ...
    path: str
    start_line: int
    end_line: int
    kind: str  # "code" | "module" | "overview" | "tool"
    cited: bool = False  # True if the answer text actually references it


@dataclass
class Answer:
    question: str
    answer: str
    mode: str  # "tool" | "rag" | "abstain"
    grounded: bool  # every [n] in the answer points at a real source (always True for tool/extractive)
    citations: list[Citation] = field(default_factory=list)
    trace: list[dict] = field(default_factory=list)


# ---- routing ---------------------------------------------------------------

_DEPS = re.compile(
    r"\bdepends? on\b|\bdependenc(y|ies) of\b|\bimported by\b|\bused by\b|\bdependents? of\b"
    r"|\bwho (uses|imports)\b|\bwhat (uses|imports)\b|\bwhat does \S+ (import|depend on)\b",
    re.I,
)
_HOTSPOTS = re.compile(
    r"\bhot ?spots?\b|\b(riskiest|risky|fragile|churn\w*)\b|\bmost (often )?(changed|edited|modified)\b"
    r"|\b(changes?|changed|edited) (the )?most\b|\bfrequently (changed|modified)\b",
    re.I,
)
_ENTRY = re.compile(
    r"\bentry ?points?\b|\bwhere (do|does|should|can) (i|we|one|it|the \w+) (start|begin)\b"
    r"|\bwhere to (start|begin)\b|\bget(ting)? started\b|\bstart reading\b",
    re.I,
)
_OVERVIEW = re.compile(
    r"\boverview\b|\barchitecture\b|\bhigh.?level\b|\bwhat (does|is) (this|the) "
    r"(repo|repository|project|codebase|code base)\b|\b(project|codebase) structure\b",
    re.I,
)
_PEOPLE = re.compile(
    r"\b(contributors?|maintainers?|owners?|experts?)\b|\bwho (works|owns|maintains|knows|should i ask)\b",
    re.I,
)
_PEOPLE_ANY = re.compile(r"\bwho\b|" + _PEOPLE.pattern, re.I)
# "... about X", "... for X": the user named something specific (but not "this repo").
_ASKS_ABOUT = re.compile(
    r"\b(about|for|on|of)\s+(?!(?:this|the)\s+(?:repo|repository|project|codebase)\b)(?:the\s+)?\w+", re.I
)

_GENERIC_NAMES = frozenset({"src", "lib", "cmd", "pkg", "test", "tests", "main", "app", "internal"})


def _word(text: str, needle: str) -> bool:
    """needle appears in text as a whole path-like word."""
    # Not followed by a word char, "/" or "-", nor by ".x" (a file extension: "scanner.go"
    # is the file, not the module). A sentence-ending "." is fine.
    return re.search(rf"(?<![\w/.-]){re.escape(needle)}(?![\w/-]|\.\w)", text) is not None


def resolve_target(question: str, repo_map: dict) -> tuple[str, str] | None:
    """Find a file or module the question talks about: ("file", path) or ("dir", path)."""
    q = question.lower()
    paths = [f["path"] for f in repo_map.get("files", [])]

    for p in sorted(paths, key=len, reverse=True):
        if p.lower() in q:
            return ("file", p)
    dirs = sorted({posixpath.dirname(p) or "." for p in paths} - {"."}, key=len, reverse=True)
    for d in dirs:
        # Generic single-segment names ("cmd", "app", "src") show up in ordinary
        # sentences. Guessing wrong would send a code question to a stats tool,
        # which is worse than falling back to retrieval, so skip them.
        if d.lower() in _GENERIC_NAMES:
            continue
        if _word(q, d.lower()):
            return ("dir", d)

    by_file: dict[str, list[str]] = defaultdict(list)
    for p in paths:
        by_file[posixpath.basename(p).lower()].append(p)
    for name, ps in by_file.items():
        if len(ps) == 1 and len(name) >= 4 and _word(q, name):
            return ("file", ps[0])

    by_dir: dict[str, list[str]] = defaultdict(list)
    for d in dirs:
        by_dir[posixpath.basename(d).lower()].append(d)
    for name, ds in by_dir.items():
        if len(ds) == 1 and name not in _GENERIC_NAMES and len(name) >= 3 and _word(q, name):
            return ("dir", ds[0])
    return None


def _module_of(target: tuple[str, str]) -> str:
    kind, path = target
    return path if kind == "dir" else (posixpath.dirname(path) or ".")


# ---- grading ---------------------------------------------------------------


def _stem(tok: str) -> str:
    for suffix in ("ing", "ed", "es", "s"):
        if tok.endswith(suffix) and len(tok) - len(suffix) >= 3:
            return tok[: -len(suffix)]
    return tok


def _content_terms(text: str) -> set[str]:
    return {_stem(t) for t in tokenize(text)}


# ---- prompts ---------------------------------------------------------------

SYSTEM_PROMPT = (
    "You are a codebase onboarding assistant helping a new engineer. "
    "Answer ONLY using the numbered sources below. After each claim, cite the source(s) "
    "inline like [1] or [2][3]. Mention file paths. If the sources do not contain the answer, "
    "say you could not find it in the indexed code. Be concise and concrete."
)

REWRITE_PROMPT = (
    "Rewrite the question as one line of search keywords for a code search engine: "
    "likely identifiers, function names, file names. Output only the keywords."
)

MAX_SOURCE_CHARS = 1500
MAX_PROMPT_CHARS = 12000


class Agent:
    def __init__(
        self,
        index: Index,
        repo_map: dict,
        client: CodemapClient | None = None,
        llm: LLM | None = None,
        k: int = 8,
        n_sources: int = 6,
        min_coverage: float = 0.4,
    ) -> None:
        self.index, self.repo_map, self.client, self.llm = index, repo_map, client, llm
        self.k, self.n_sources, self.min_coverage = k, n_sources, min_coverage

    # -- entry point --

    def ask(self, question: str) -> Answer:
        trace: list[dict] = []
        tool = self._route(question, trace)
        if tool is not None:
            return tool
        return self._rag(question, trace)

    # -- 1. route to structured tools --

    def _route(self, question: str, trace: list[dict]) -> Answer | None:
        target = resolve_target(question, self.repo_map)
        intent = None
        if _DEPS.search(question) and target:
            intent = "dependencies"
        elif _HOTSPOTS.search(question):
            intent = "hotspots"
        elif _ENTRY.search(question):
            intent = "entry_points"
        elif _OVERVIEW.search(question):
            intent = "overview"
        elif _PEOPLE_ANY.search(question) and (target or _PEOPLE.search(question)):
            intent = "owners"
        trace.append({"step": "route", "intent": intent or "search", "target": target})
        if intent is None:
            return None

        result = getattr(self, f"_tool_{intent}")(target)
        if result is None:  # the tool could not answer: fall back to retrieval
            trace.append({"step": "tool_unavailable", "intent": intent})
            return None
        text, label, path = result
        if intent == "owners" and not target and _ASKS_ABOUT.search(question):
            # The user named something, but we could not match it to a file or module.
            # Say so instead of silently answering a different (repo-wide) question.
            text = ("I could not match that to a specific file or module in the repository, "
                    "so this is for the whole repository. " + text)
        return Answer(
            question=question,
            answer=text,
            mode="tool",
            grounded=True,
            citations=[Citation(1, label, path, 0, 0, "tool", cited=True)],
            trace=trace,
        )

    def _tool_owners(self, target):
        if not self.repo_map.get("gitAvailable"):
            return ("There is no git history for this repository, so I cannot tell who works on it.", "git history", ".")
        path = target[1] if target else ""
        if target:
            if self.client is None:
                return None
            try:
                people = self.client.contributors(path)
            except CodemapError:
                return None
        else:
            people = self.repo_map.get("contributors") or []
        where = f"`{path}`" if path else "this repository"
        if not people:
            return (f"I found no commits touching {where} in the analysed time window.", "git history", path or ".")
        listing = "; ".join(
            f"{p['name']} ({p['changes']} edits across {p['files']} files)" for p in people[:5]
        )
        return (
            f"People who changed {where} the most: {listing}. They are the best people to ask about it.",
            f"git history: {path or 'repository'}",
            path or ".",
        )

    def _tool_hotspots(self, target):
        if not self.repo_map.get("gitAvailable"):
            return ("There is no git history for this repository, so I cannot compute hotspots.", "git history", ".")
        hot = self.repo_map.get("hotspots") or []
        if not hot:
            return ("No hotspots found in the analysed time window.", "git history", ".")
        lines = [
            f"{h['path']}: {h['commits']} commits, {h['lines']} lines" for h in hot[:5]
        ]
        return (
            "Hotspots (large files that change often; read and change them carefully):\n- " + "\n- ".join(lines),
            "git hotspots",
            ".",
        )

    def _tool_entry_points(self, target):
        entries = self.repo_map.get("entryPoints") or []
        core = self.repo_map.get("mostImported") or []
        if not entries and not core:
            return None
        parts = []
        if entries:
            parts.append("Start reading at: " + ", ".join(entries) + ".")
        if core:
            parts.append(
                "The core modules everything else depends on: "
                + ", ".join(f"{m['name']} (used by {m['fanIn']} modules)" for m in core[:4])
                + "."
            )
        return (" ".join(parts), "entry points and core modules", ".")

    def _tool_dependencies(self, target):
        module = _module_of(target)
        edges = (self.repo_map.get("graph") or {}).get("edges") or []
        deps = sorted({e["to"] for e in edges if e["from"] == module})
        users = sorted({e["from"] for e in edges if e["to"] == module})
        text = (
            f"Module `{module}` depends on: {', '.join(deps) or 'nothing else in this repository'}. "
            f"It is used by: {', '.join(users) or 'no other module'}."
        )
        return (text, f"dependency graph: {module}", module)

    def _tool_overview(self, target):
        ov = self.index.overview
        if ov is None:
            return None
        return (ov.text, ov.label, ".")

    # -- 2. retrieval-augmented answer --

    def _rag(self, question: str, trace: list[dict]) -> Answer:
        hits = self.index.search(question, k=self.k)
        coverage = self._coverage(question, hits)
        trace.append({"step": "retrieve", "query": question, "hits": [h.chunk.label for h in hits], "coverage": round(coverage, 2)})

        if not self._ok(question, coverage, hits):
            rewritten = self._rewrite(question)
            if rewritten and rewritten != question:
                hits2 = self.index.search(rewritten, k=self.k)
                cov2 = self._coverage(question, hits2)  # always judged against the ORIGINAL question
                trace.append({"step": "rewrite", "query": rewritten, "hits": [h.chunk.label for h in hits2], "coverage": round(cov2, 2)})
                if cov2 > coverage:
                    hits, coverage = hits2, cov2

        if not self._ok(question, coverage, hits):
            trace.append({"step": "abstain", "coverage": round(coverage, 2)})
            return self._abstain(question, hits, trace)

        sources = self._sources(hits)
        trace.append({"step": "context", "sources": [s.label for s in sources]})
        return self._generate(question, sources, trace)

    def _coverage(self, question: str, hits: list[Hit]) -> float:
        """Fraction of the question's content terms found in the top-3 chunks."""
        want = _content_terms(question)
        if not want or not hits:
            return 0.0
        have: set[str] = set()
        for h in hits[:3]:
            have |= {_stem(t) for t in self.index.tokens_of(h.chunk)}
        return len(want & have) / len(want)

    def _ok(self, question: str, coverage: float, hits: list[Hit]) -> bool:
        if not hits:
            return False
        n_terms = len(_content_terms(question))
        needed = 1.0 if n_terms == 1 else self.min_coverage
        return coverage >= needed

    def _rewrite(self, question: str) -> str:
        if self.llm is not None:
            try:
                return self.llm.complete(REWRITE_PROMPT, question, max_tokens=60).splitlines()[0]
            except LLMError:
                pass
        # Heuristic fallback: add stems so "counts"/"counting" also match "count".
        tokens = tokenize(question)
        return " ".join(dict.fromkeys(tokens + [_stem(t) for t in tokens]))

    def _sources(self, hits: list[Hit]) -> list[Chunk]:
        """Top hits, plus architectural context from the dependency graph."""
        chosen = [h.chunk for h in hits[: self.n_sources]]
        have = {c.id for c in chosen}
        top = chosen[0]
        extra: list[Chunk] = []
        mod = self.index.module_chunk.get(top.module)
        if mod is not None:
            extra.append(mod)  # what the top hit's module is, depends on, is used by
        edges = (self.repo_map.get("graph") or {}).get("edges") or []
        for dep in sorted({e["to"] for e in edges if e["from"] == top.module})[:1]:
            neighbour = self.index.module_chunk.get(dep)  # the module the top hit leans on most
            if neighbour is not None:
                extra.append(neighbour)
        for c in extra:
            if c.id not in have:
                chosen.append(c)
                have.add(c.id)
        return chosen

    # -- 3. generation --

    def _generate(self, question: str, sources: list[Chunk], trace: list[dict]) -> Answer:
        cites = [
            Citation(i, c.label, c.path, c.start_line, c.end_line, c.kind)
            for i, c in enumerate(sources, 1)
        ]
        if self.llm is None:
            return self._extractive(question, sources, cites, trace, note="no language model is configured")

        try:
            text = self.llm.complete(SYSTEM_PROMPT, self._prompt(question, sources))
        except LLMError as exc:
            trace.append({"step": "llm_error", "error": str(exc)})
            return self._extractive(question, sources, cites, trace, note="the language model was unreachable")

        used = {int(n) for n in re.findall(r"\[(\d+)\]", text)}
        valid = {n for n in used if 1 <= n <= len(sources)}
        invalid = used - valid
        for c in cites:
            c.cited = c.n in valid
        grounded = bool(valid) and not invalid
        trace.append({"step": "generate", "cited": sorted(valid), "invalid_citations": sorted(invalid)})
        return Answer(question, text, "rag", grounded, cites, trace)

    def _prompt(self, question: str, sources: list[Chunk]) -> str:
        blocks, size = [], 0
        for i, c in enumerate(sources, 1):
            body = c.text[:MAX_SOURCE_CHARS]
            block = f"[{i}] {c.label}\n```{c.language.lower()}\n{body}\n```"
            if size + len(block) > MAX_PROMPT_CHARS:
                break
            blocks.append(block)
            size += len(block)
        return f"Question: {question}\n\nSources:\n\n" + "\n\n".join(blocks)

    def _extractive(self, question, sources, cites, trace, note) -> Answer:
        lines = [f"Most relevant places in the code ({note}, so these are search results, not a written answer):"]
        for c, chunk in zip(cites, sources):
            c.cited = True
            lines.append(f"[{c.n}] {c.label}: {_headline(chunk)}")
        trace.append({"step": "extractive", "reason": note})
        return Answer(question, "\n".join(lines), "rag", True, cites, trace)

    def _abstain(self, question: str, hits: list[Hit], trace: list[dict]) -> Answer:
        closest = [h.chunk.label for h in hits[:3]]
        text = "I could not find evidence for that in the indexed code."
        if closest:
            text += " The closest matches were: " + ", ".join(closest) + ", but they do not seem to answer the question."
        return Answer(question, text, "abstain", True, [], trace)


def _headline(chunk: Chunk) -> str:
    """One representative line of a chunk: a declaration if there is one."""
    lines = [ln for ln in chunk.text.splitlines() if ln.strip()]
    for ln in lines:
        if is_boundary(ln):
            return ln.strip()[:120]
    return (lines[0].strip() if lines else "")[:120]