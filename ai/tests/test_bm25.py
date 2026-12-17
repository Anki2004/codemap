from codemap_ai.bm25 import BM25, tokenize


def test_tokenize_splits_camel_and_snake_case_but_keeps_the_whole_identifier():
    assert {"countlines", "count", "lines"} <= set(tokenize("CountLines"))
    assert {"read_file", "read", "file"} <= set(tokenize("read_file"))
    assert {"httpserver", "http", "server"} <= set(tokenize("HTTPServer"))


def test_tokenize_drops_question_filler_and_single_letters():
    assert tokenize("How does the scanner work?") == ["scanner"]
    assert "x" not in tokenize("x := 1")


def test_rarer_terms_rank_higher():
    docs = [
        tokenize("worker pool counts lines"),
        tokenize("parse the gitignore rules"),
        tokenize("worker handles requests"),
    ]
    bm = BM25(docs)
    top = bm.search(tokenize("gitignore worker"), k=3)
    assert top[0][0] == 1  # "gitignore" is rare, "worker" is in two docs


def test_unknown_terms_match_nothing():
    bm = BM25([tokenize("alpha beta")])
    assert bm.search(["zzz"]) == []
    assert BM25([]).search(["a"]) == []


def test_results_are_deterministic_and_limited():
    bm = BM25([tokenize("same words")] * 5)
    out = bm.search(tokenize("same words"), k=3)
    assert [i for i, _ in out] == [0, 1, 2]