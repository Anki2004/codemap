from codemap_ai.chunking import assign_ids, chunk_file, is_boundary, module_chunks, split_lines
from tests.fakes import repo_map


def test_short_file_is_one_chunk():
    parts = split_lines("a\nb\nc\n")
    assert parts == [(1, 3, "a\nb\nc")]


def test_empty_and_blank_files_have_no_chunks():
    assert split_lines("") == []
    assert split_lines("\n\n   \n") == []


def test_boundaries_are_top_level_declarations_only():
    assert is_boundary("func main() {")
    assert is_boundary("def handler(x):")
    assert is_boundary("class User:")
    assert not is_boundary("    def method(self):")  # indented
    assert not is_boundary("x := 1")


def _functions(n: int) -> str:
    return "\n".join(f"func f{i}() {{\n\tx := {i}\n\treturn x\n}}\n" for i in range(n))


def test_long_file_splits_at_declaration_boundaries():
    content = _functions(100)  # 500 lines
    lines = content.splitlines()
    parts = split_lines(content)
    assert len(parts) > 3
    for start, end, text in parts:
        assert end - start + 1 <= 90
        assert text == "\n".join(lines[start - 1 : end])
    for _, end, _ in parts[:-1]:
        assert is_boundary(lines[end]), "a chunk should end right before a declaration"


def test_chunks_cover_every_line_and_overlap():
    content = _functions(100)
    n = len(content.splitlines())
    parts = split_lines(content)
    covered = set()
    for start, end, _ in parts:
        covered |= set(range(start, end + 1))
    assert covered == set(range(1, n + 1))
    for (_, prev_end, _), (next_start, _, _) in zip(parts, parts[1:]):
        assert next_start <= prev_end  # overlap


def test_file_without_boundaries_still_terminates():
    content = "\n".join(f"x{i} = {i}" for i in range(500))
    parts = split_lines(content)
    assert parts[-1][1] == 500
    assert all(end - start + 1 <= 90 for start, end, _ in parts)


def test_chunk_file_sets_module_and_label():
    (c,) = chunk_file("scanner/scanner.go", "Go", "package scanner\n")
    assert c.module == "scanner"
    assert c.label == "scanner/scanner.go:1-1"
    assert "scanner/scanner.go" in c.indexed_text  # path is searchable


def test_module_chunks_describe_the_graph():
    chunks = {c.path: c for c in module_chunks(repo_map())}
    server = chunks["server"]
    assert server.kind == "module"
    assert "Depends on: scanner" in server.text
    assert "Used by: cmd" in server.text
    assert "Entry points: cmd/main.go" in chunks["cmd"].text
    assert "scanner/scanner.go (5 commits)" in chunks["scanner"].text
    overview = chunks["."]
    assert overview.kind == "overview" and "Alice" in overview.text


def test_assign_ids_is_sequential():
    chunks = assign_ids(module_chunks(repo_map()))
    assert [c.id for c in chunks] == list(range(len(chunks)))