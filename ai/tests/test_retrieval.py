import pytest

from codemap_ai.embedders import HashingEmbedder, make_embedder
from codemap_ai.indexer import build_index
from tests.fakes import FakeClient


@pytest.fixture(scope="module")
def bm25_index():
    index, _ = build_index(FakeClient(), None)
    return index


@pytest.fixture(scope="module")
def hybrid_index():
    index, _ = build_index(FakeClient(), HashingEmbedder(256))
    return index


def test_build_index_has_code_module_and_overview_chunks(bm25_index):
    kinds = {c.kind for c in bm25_index.chunks}
    assert kinds == {"code", "module", "overview"}
    assert [c.id for c in bm25_index.chunks] == list(range(len(bm25_index.chunks)))


def test_bm25_finds_the_right_file(bm25_index):
    top = bm25_index.search("how does the worker pool count lines", k=3)[0]
    assert top.chunk.path == "scanner/scanner.go"
    assert "bm25" in top.ranks


def test_identifier_queries_hit_exactly(bm25_index):
    assert bm25_index.search("countConcurrent", k=1)[0].chunk.path == "scanner/scanner.go"
    assert bm25_index.search("handleFile traversal", k=1)[0].chunk.path == "server/server.go"


def test_kinds_filter(bm25_index):
    hits = bm25_index.search("scanner", k=10, kinds={"module"})
    assert hits and all(h.chunk.kind == "module" for h in hits)


def test_no_match_returns_nothing(bm25_index):
    assert bm25_index.search("quantum entanglement", k=5) == []


def test_hybrid_fuses_both_rankings(hybrid_index):
    assert hybrid_index.has_dense
    hits = hybrid_index.search("worker pool count lines", k=5, mode="hybrid")
    assert hits[0].chunk.path == "scanner/scanner.go"
    assert set(hits[0].ranks) == {"bm25", "dense"}


def test_hybrid_without_embedder_falls_back_to_bm25(bm25_index):
    hits = bm25_index.search("worker pool", k=3, mode="hybrid")
    assert hits and set(hits[0].ranks) == {"bm25"}


def test_dense_mode_only_uses_dense(hybrid_index):
    hits = hybrid_index.search("worker pool", k=3, mode="dense")
    assert hits and set(hits[0].ranks) == {"dense"}


def test_test_files_are_demoted_unless_the_question_is_about_tests():
    from codemap_ai.chunking import Chunk, assign_ids
    from codemap_ai.retrieval import Index

    body = "func parse() { parse the config }"
    chunks = assign_ids([
        Chunk(-1, "pkg/parse_test.go", 1, 1, "Go", "pkg", body),  # listed first on purpose
        Chunk(-1, "pkg/parse.go", 1, 1, "Go", "pkg", body),
    ])
    index = Index(chunks)
    assert index.search("how does parse work", k=2)[0].chunk.path == "pkg/parse.go"
    assert index.search("parse test", k=2)[0].chunk.path == "pkg/parse_test.go"


def test_is_test_path_conventions():
    from codemap_ai.chunking import is_test_path

    for p in ["a/b_test.go", "tests/x.py", "a/test_x.py", "web/x.test.ts", "a/__tests__/x.js", "a/test/helpers.go"]:
        assert is_test_path(p), p
    for p in ["a/contest.go", "a/latest.go", "a/testing_utils_doc.md", "src/attest.py"]:
        assert not is_test_path(p), p


def test_make_embedder_specs():
    assert make_embedder("") is None
    assert make_embedder("none") is None
    assert isinstance(make_embedder("hash:64"), HashingEmbedder)
    with pytest.raises(ValueError):
        make_embedder("nonsense:1")


def test_files_that_fail_to_load_are_skipped():
    class Flaky(FakeClient):
        def file(self, path):
            if path == "cmd/main.go":
                return super().file("does/not/exist")  # raises CodemapError
            return super().file(path)

    index, _ = build_index(Flaky(), None)
    assert all(c.path != "cmd/main.go" for c in index.chunks if c.kind == "code")