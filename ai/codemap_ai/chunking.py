"""Turning files and the repo map into searchable chunks.

Two kinds of chunk go into the index:

* code chunks: windows of a source file, cut at declaration boundaries
  (`func`, `def`, `class`, ...) when possible so a function is not split
  in the middle;
* summary chunks: one per module (directory) plus a repository overview,
  synthesised from the Go engine's graph and git data. These let the system
  answer architecture questions that no single source file answers.
"""

from __future__ import annotations

import posixpath
import re
from collections import Counter, defaultdict
from dataclasses import dataclass, replace

_DECL = re.compile(
    r"^(func |def |class |type |struct |interface |enum |impl |fn |async def |"
    r"export |public |private |protected |package |module\.exports|const [A-Z]|var [A-Z]|#{1,3} )"
)


def is_boundary(line: str) -> bool:
    """True for a top-level declaration line (not indented)."""
    return bool(line) and not line[0].isspace() and bool(_DECL.match(line))


def is_test_path(path: str) -> bool:
    """Heuristic: does this path look like a test file (Go, Python, JS/TS conventions)?"""
    p = path.lower()
    name = posixpath.basename(p)
    return (
        name.endswith("_test.go")
        or name.startswith("test_")
        or name.endswith("_test.py")
        or ".test." in name
        or ".spec." in name
        or any(seg in ("test", "tests", "__tests__") for seg in p.split("/")[:-1])
    )


@dataclass(frozen=True)
class Chunk:
    id: int
    path: str  # file path, module directory, or "." for the overview
    start_line: int  # 1-based, inclusive (1 for summaries)
    end_line: int
    language: str
    module: str  # directory the chunk belongs to
    text: str
    kind: str = "code"  # "code" | "module" | "overview"

    @property
    def label(self) -> str:
        """How this chunk is cited."""
        if self.kind == "module":
            return f"module {self.path}"
        if self.kind == "overview":
            return "repository overview"
        return f"{self.path}:{self.start_line}-{self.end_line}"

    @property
    def indexed_text(self) -> str:
        """What gets tokenised/embedded: the path helps match file and module names."""
        if self.kind == "code":
            return f"{self.path}\n{self.text}"
        return f"{self.kind} {self.path}\n{self.text}"


def split_lines(
    content: str, target: int = 50, max_lines: int = 90, overlap: int = 8
) -> list[tuple[int, int, str]]:
    """Split text into (start_line, end_line, text) windows, 1-based inclusive.

    A window is at least `target` lines (unless it is the last) and at most
    `max_lines`. It ends at the first declaration boundary after `target`,
    else at the last blank line before `max_lines`, else at `max_lines`.
    Consecutive windows overlap by `overlap` lines for context.
    """
    lines = content.splitlines()
    n = len(lines)
    if n == 0 or not content.strip():
        return []
    if n <= max_lines:
        return [(1, n, "\n".join(lines))]

    out: list[tuple[int, int, str]] = []
    start = 0
    while start < n:
        end = min(start + max_lines, n)
        if end < n:
            end = _choose_end(lines, start, end, target)
        text = "\n".join(lines[start:end])
        if text.strip():
            out.append((start + 1, end, text))
        if end >= n:
            break
        start = max(end - overlap, start + 1)  # always make progress
    return out


def _choose_end(lines: list[str], start: int, end: int, target: int) -> int:
    lo = start + target
    for i in range(lo, end):
        if is_boundary(lines[i]):
            return i
    for i in range(end - 1, lo - 1, -1):
        if not lines[i].strip():
            return i + 1
    return end


def chunk_file(path: str, language: str, content: str, **kw: int) -> list[Chunk]:
    """Chunks for one file. Ids are assigned later by the indexer."""
    module = posixpath.dirname(path) or "."
    return [
        Chunk(-1, path, a, b, language, module, text)
        for a, b, text in split_lines(content, **kw)
    ]


def _module_of(path: str) -> str:
    return posixpath.dirname(path) or "."


def module_chunks(repo_map: dict) -> list[Chunk]:
    """Summary chunks built only from the repo map (no file contents)."""
    files = repo_map.get("files") or []
    edges = (repo_map.get("graph") or {}).get("edges") or []
    entry = set(repo_map.get("entryPoints") or [])

    by_dir: dict[str, list[dict]] = defaultdict(list)
    for f in files:
        by_dir[_module_of(f["path"])].append(f)

    deps: dict[str, set[str]] = defaultdict(set)
    users: dict[str, set[str]] = defaultdict(set)
    for e in edges:
        deps[e["from"]].add(e["to"])
        users[e["to"]].add(e["from"])

    hot: dict[str, list[dict]] = defaultdict(list)
    for h in repo_map.get("hotspots") or []:
        hot[_module_of(h["path"])].append(h)

    chunks: list[Chunk] = []
    for d, fs in sorted(by_dir.items()):
        langs = Counter(f["language"] for f in fs).most_common()
        total = sum(f["lines"] for f in fs)
        parts = [
            f"Module {d}: {len(fs)} files, {total} lines "
            f"({', '.join(name for name, _ in langs)})",
            "Files: " + ", ".join(sorted(posixpath.basename(f["path"]) for f in fs)),
        ]
        if deps[d]:
            parts.append("Depends on: " + ", ".join(sorted(deps[d])))
        if users[d]:
            parts.append("Used by: " + ", ".join(sorted(users[d])))
        eps = sorted(f["path"] for f in fs if f["path"] in entry)
        if eps:
            parts.append("Entry points: " + ", ".join(eps))
        if hot[d]:
            parts.append(
                "Hotspots: "
                + ", ".join(f"{h['path']} ({h['commits']} commits)" for h in hot[d])
            )
        chunks.append(Chunk(-1, d, 1, 1, "module", d, "\n".join(parts), kind="module"))

    chunks.append(_overview_chunk(repo_map))
    return chunks


def _overview_chunk(repo_map: dict) -> Chunk:
    langs = sorted((repo_map.get("byLanguage") or {}).items(), key=lambda kv: -kv[1])
    parts = [
        f"Repository overview: {len(repo_map.get('files') or [])} files, "
        f"{repo_map.get('totalLines', 0)} lines. "
        + "Languages: "
        + ", ".join(f"{name} ({n} lines)" for name, n in langs[:6])
    ]
    if repo_map.get("entryPoints"):
        parts.append("Entry points (where execution starts): " + ", ".join(repo_map["entryPoints"]))
    if repo_map.get("mostImported"):
        parts.append(
            "Core modules (most imported by others): "
            + ", ".join(f"{m['name']} (used by {m['fanIn']})" for m in repo_map["mostImported"][:5])
        )
    if repo_map.get("hotspots"):
        parts.append(
            "Hotspots (large files that change often): "
            + ", ".join(f"{h['path']} ({h['commits']} commits)" for h in repo_map["hotspots"][:5])
        )
    if repo_map.get("contributors"):
        parts.append(
            "Top contributors: "
            + ", ".join(f"{c['name']} ({c['changes']} edits)" for c in repo_map["contributors"][:5])
        )
    return Chunk(-1, ".", 1, 1, "overview", ".", "\n".join(parts), kind="overview")


def assign_ids(chunks: list[Chunk]) -> list[Chunk]:
    return [replace(c, id=i) for i, c in enumerate(chunks)]