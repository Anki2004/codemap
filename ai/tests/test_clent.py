import httpx
import pytest
from fastapi.testclient import TestClient

from codemap_ai.api import create_app
from codemap_ai.client import CodemapClient, CodemapError
from codemap_ai.llm import LLMError, OpenAICompatLLM, llm_from_env
from codemap_ai.service import Service
from tests.fakes import FakeClient, FakeLLM

# ---- CodemapClient -----------------------------------------------------------


def make_client(handler, token="tok"):
    return CodemapClient("http://go.test", token=token, transport=httpx.MockTransport(handler))


def test_client_sends_token_and_query_params():
    seen = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["auth"] = request.headers.get("authorization")
        seen["url"] = str(request.url)
        return httpx.Response(200, json={"content": "x"})

    assert make_client(handler).file("a/b.go") == {"content": "x"}
    assert seen["auth"] == "Bearer tok"
    assert seen["url"] == "http://go.test/api/file?path=a%2Fb.go"


def test_client_maps_http_errors_to_codemap_error():
    def handler(request):
        return httpx.Response(404, json={"error": "file not found in scanned set"})

    with pytest.raises(CodemapError, match="file not found in scanned set"):
        make_client(handler).file("nope")


def test_client_maps_connection_errors_and_health_is_false():
    def handler(request):
        raise httpx.ConnectError("refused")

    c = make_client(handler)
    with pytest.raises(CodemapError, match="cannot reach"):
        c.repo_map()
    assert c.health() is False


def test_client_omits_empty_params():
    urls = []

    def handler(request):
        urls.append(str(request.url))
        return httpx.Response(200, json=[])

    make_client(handler).contributors("")
    assert urls == ["http://go.test/api/contributors"]


# ---- LLM client --------------------------------------------------------------


def test_llm_posts_openai_style_request_and_strips_reply():
    seen = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["path"] = request.url.path
        seen["auth"] = request.headers.get("authorization")
        seen["body"] = request.read().decode()
        return httpx.Response(200, json={"choices": [{"message": {"content": "  hello \n"}}]})

    llm = OpenAICompatLLM("m1", base_url="http://llm.test/v1", api_key="k", transport=httpx.MockTransport(handler))
    assert llm.complete("sys", "usr") == "hello"
    assert seen["path"] == "/v1/chat/completions" and seen["auth"] == "Bearer k"
    assert '"model":"m1"' in seen["body"].replace(" ", "")


@pytest.mark.parametrize(
    "response",
    [
        httpx.Response(500, text="boom"),
        httpx.Response(200, json={"choices": []}),
        httpx.Response(200, json={"choices": [{"message": {"content": "   "}}]}),
    ],
)
def test_llm_errors_are_normalised(response):
    llm = OpenAICompatLLM("m", transport=httpx.MockTransport(lambda r: response))
    with pytest.raises(LLMError):
        llm.complete("s", "u")


def test_llm_from_env():
    assert llm_from_env({}) is None
    llm = llm_from_env({"CODEMAP_LLM_MODEL": "qwen2.5-coder:3b"})
    assert llm is not None and llm.model == "qwen2.5-coder:3b"


# ---- HTTP API ----------------------------------------------------------------


def make_api(token=None, fail=False, llm=None):
    svc = Service(FakeClient(fail=fail), llm=llm)
    return TestClient(create_app(svc, token=token))


def test_health_needs_no_token():
    assert make_api(token="t").get("/health").json() == {"status": "ok"}


def test_token_is_required_elsewhere():
    api = make_api(token="t")
    assert api.post("/ask", json={"question": "hi"}).status_code == 401
    assert api.post("/ask", json={"question": "hi"}, headers={"Authorization": "Bearer bad"}).status_code == 401
    ok = api.post("/ask", json={"question": "Which files are hotspots?"}, headers={"Authorization": "Bearer t"})
    assert ok.status_code == 200 and ok.json()["mode"] == "tool"


def test_index_search_and_status():
    api = make_api()
    status = api.post("/index").json()
    assert status["indexed"] and status["chunks"] > 5 and not status["llm_configured"]
    hits = api.post("/search", json={"query": "worker pool", "k": 2}).json()["hits"]
    assert hits[0]["path"] == "scanner/scanner.go" and "text" in hits[0]
    assert api.get("/status").json()["indexed"] is True


def test_ask_returns_the_full_answer_object():
    body = make_api(llm=FakeLLM("See [1].")).post("/ask", json={"question": "how does the worker pool count lines"}).json()
    assert body["mode"] == "rag" and body["grounded"] is True
    assert body["citations"][0]["path"] == "scanner/scanner.go"
    assert isinstance(body["trace"], list)


def test_validation_errors():
    api = make_api()
    assert api.post("/search", json={"query": "x", "mode": "magic"}).status_code == 422
    assert api.post("/search", json={"query": ""}).status_code == 422
    assert api.post("/ask", json={}).status_code == 422


def test_go_server_down_is_a_502_not_a_crash():
    api = make_api(fail=True)
    assert api.post("/index").status_code == 502
    assert api.post("/ask", json={"question": "anything"}).status_code == 502