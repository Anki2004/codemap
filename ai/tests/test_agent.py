import pytest

from codemap_ai.agent import Agent, resolve_target
from codemap_ai.indexer import build_index
from tests.fakes import FakeClient, FakeLLM, repo_map


def make_agent(llm=None):
    client = FakeClient()
    index, rmap = build_index(client, None)
    return Agent(index, rmap, client=client, llm=llm), client


# ---- target resolution -------------------------------------------------------


@pytest.mark.parametrize(
    "question, expected",
    [
        ("who changed server/server.go?", ("file", "server/server.go")),
        ("who owns the scanner?", ("dir", "scanner")),
        ("what depends on the gitignore module", ("dir", "gitignore")),
        ("tell me about scanner.go", ("file", "scanner/scanner.go")),
        ("who owns the cmd folder", None),  # "cmd" is too generic to guess
        ("how does CountLines work", None),
    ],
)
def test_resolve_target(question, expected):
    assert resolve_target(question, repo_map()) == expected


# ---- routing to structured tools ---------------------------------------------


def test_owner_question_uses_git_history_not_retrieval():
    agent, client = make_agent()
    ans = agent.ask("Who should I ask about the scanner?")
    assert ans.mode == "tool" and "Alice" in ans.answer
    assert client.contributor_calls == ["scanner"]
    assert ans.trace[0]["intent"] == "owners"


def test_unmatched_owner_target_is_stated_not_hidden():
    agent, client = make_agent()
    # "cmd" is too generic to resolve, so this falls back to repo-wide contributors, and says so.
    ans = agent.ask("Who should I ask about cmd?")
    assert ans.mode == "tool" and "could not match" in ans.answer and "whole repository" in ans.answer
    assert client.contributor_calls == []  # repo-wide data comes from the map, not a per-path call


@pytest.mark.parametrize("q", ["Who are the main contributors?", "Who works on this repo?", "Who should I ask about the codebase?"])
def test_repo_wide_people_questions_have_no_caveat(q):
    ans = make_agent()[0].ask(q)
    assert ans.mode == "tool" and "could not match" not in ans.answer


def test_hotspots_question():
    ans = make_agent()[0].ask("Which files are hotspots?")
    assert ans.mode == "tool" and "scanner/scanner.go" in ans.answer


def test_where_to_start_question():
    ans = make_agent()[0].ask("Where should I start reading?")
    assert ans.mode == "tool" and "cmd/main.go" in ans.answer and "scanner" in ans.answer


def test_dependency_question():
    ans = make_agent()[0].ask("What does the server module depend on?")
    assert ans.mode == "tool"
    assert "depends on: scanner" in ans.answer and "used by: cmd" in ans.answer


def test_overview_question():
    ans = make_agent()[0].ask("Give me an overview of the architecture")
    assert ans.mode == "tool" and "Repository overview" in ans.answer


def test_who_wrote_a_function_is_not_a_people_question():
    ans = make_agent()[0].ask("Who wrote countLines?")
    assert ans.trace[0]["intent"] == "search"  # needs code retrieval, not git stats


def test_tool_unavailable_falls_back_to_retrieval():
    agent, _ = make_agent()
    agent.client = None  # owners-of-a-module needs the Go server
    ans = agent.ask("Who owns the scanner?")
    assert ans.mode != "tool"
    assert any(s["step"] == "tool_unavailable" for s in ans.trace)


def test_no_git_history_is_reported_honestly():
    agent, _ = make_agent()
    agent.repo_map = {**agent.repo_map, "gitAvailable": False}
    ans = agent.ask("Which files are hotspots?")
    assert "no git history" in ans.answer.lower()


# ---- retrieval-augmented answers ---------------------------------------------


def test_without_llm_returns_cited_search_results():
    ans = make_agent()[0].ask("how does the worker pool count lines")
    assert ans.mode == "rag" and ans.grounded
    assert ans.citations[0].path == "scanner/scanner.go"
    assert "no language model is configured" in ans.answer
    assert all(c.cited for c in ans.citations)


def test_graph_context_is_added_to_the_sources():
    ans = make_agent()[0].ask("how is path traversal prevented")
    labels = [c.label for c in ans.citations]
    assert labels[0].startswith("server/server.go")
    assert "module server" in labels  # architecture context for the top hit's module
    assert "module scanner" in labels  # ...and the module it depends on


def test_llm_answer_is_checked_against_its_sources():
    llm = FakeLLM("The worker pool lives in the scanner [1].")
    ans = make_agent(llm)[0].ask("how does the worker pool count lines")
    assert ans.mode == "rag" and ans.grounded
    assert [c.n for c in ans.citations if c.cited] == [1]
    system, user = llm.calls[0]
    assert "ONLY" in system and "scanner/scanner.go" in user and "Question:" in user


def test_invalid_citation_marks_answer_ungrounded():
    ans = make_agent(FakeLLM("It is in [1] and also [42]."))[0].ask("how does the worker pool count lines")
    assert not ans.grounded
    assert ans.trace[-1]["invalid_citations"] == [42]


def test_answer_with_no_citations_is_ungrounded():
    ans = make_agent(FakeLLM("Probably somewhere."))[0].ask("how does the worker pool count lines")
    assert not ans.grounded


def test_llm_failure_falls_back_to_extractive_answer():
    ans = make_agent(FakeLLM(fail=True))[0].ask("how does the worker pool count lines")
    assert ans.mode == "rag" and "unreachable" in ans.answer
    assert any(s["step"] == "llm_error" for s in ans.trace)


def test_abstains_when_nothing_matches():
    llm = FakeLLM()
    ans = make_agent(llm)[0].ask("quantum entanglement blockchain recipe")
    assert ans.mode == "abstain" and not ans.citations
    assert "could not find" in ans.answer
    assert llm.calls == [] or all("keywords" in s for s, _ in llm.calls)  # never asked to answer


def test_abstains_when_hits_do_not_cover_the_question():
    # "scanner" matches, but the other four terms appear nowhere in the code.
    ans = make_agent()[0].ask("scanner kubernetes helm terraform ansible")
    assert ans.mode == "abstain"
    assert ans.trace[-1]["step"] == "abstain"


def test_heuristic_rewrite_adds_stems():
    agent, _ = make_agent()
    rewritten = agent._rewrite("counting workers")
    assert "count" in rewritten.split() and "worker" in rewritten.split()


def test_llm_rewrite_is_used_when_available():
    llm = FakeLLM("countLines pooled buffer\nextra line ignored")
    agent, _ = make_agent(llm)
    assert agent._rewrite("hmm what") == "countLines pooled buffer"