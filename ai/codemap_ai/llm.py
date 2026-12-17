"""A tiny client for any OpenAI-compatible chat endpoint.

Works unchanged with local servers (Ollama, LM Studio, llama.cpp's server,
vLLM) and hosted ones. Local default: Ollama on its standard port.

    ollama pull qwen2.5-coder:3b
    export CODEMAP_LLM_MODEL=qwen2.5-coder:3b
"""

from __future__ import annotations

import os
from typing import Mapping, Protocol

import httpx


class LLMError(RuntimeError):
    """The language model could not be reached or returned nothing usable."""


class LLM(Protocol):
    def complete(self, system: str, user: str, max_tokens: int = 700) -> str: ...


class OpenAICompatLLM:
    def __init__(
        self,
        model: str,
        base_url: str = "http://localhost:11434/v1",
        api_key: str | None = None,
        timeout: float = 120.0,
        transport: httpx.BaseTransport | None = None,
    ) -> None:
        headers = {"Authorization": f"Bearer {api_key}"} if api_key else {}
        self.model = model
        self._http = httpx.Client(
            base_url=base_url.rstrip("/"), headers=headers, timeout=timeout, transport=transport
        )

    def complete(self, system: str, user: str, max_tokens: int = 700) -> str:
        payload = {
            "model": self.model,
            "messages": [
                {"role": "system", "content": system},
                {"role": "user", "content": user},
            ],
            "temperature": 0.1,  # low: we want faithful answers, not creative ones
            "max_tokens": max_tokens,
        }
        try:
            resp = self._http.post("/chat/completions", json=payload)
            resp.raise_for_status()
            text = resp.json()["choices"][0]["message"]["content"]
        except (httpx.HTTPError, KeyError, IndexError, ValueError) as exc:
            raise LLMError(f"LLM request failed: {exc}") from exc
        if not text or not text.strip():
            raise LLMError("LLM returned an empty answer")
        return text.strip()


def llm_from_env(env: Mapping[str, str] | None = None) -> OpenAICompatLLM | None:
    """Build an LLM from CODEMAP_LLM_* variables, or None when no model is configured
    (the agent then falls back to returning retrieved code without a written answer)."""
    env = os.environ if env is None else env
    model = env.get("CODEMAP_LLM_MODEL", "").strip()
    if not model:
        return None
    return OpenAICompatLLM(
        model=model,
        base_url=env.get("CODEMAP_LLM_BASE_URL", "http://localhost:11434/v1"),
        api_key=env.get("CODEMAP_LLM_API_KEY") or None,
    )