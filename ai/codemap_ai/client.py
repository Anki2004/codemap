"""HTTP client for the Go `codemap serve` API."""

from __future__ import annotations

from typing import Any

import httpx


class CodemapError(RuntimeError):
    """The Go server could not be reached, or it answered with an error."""


class CodemapClient:
    """Thin wrapper over the endpoints documented in internal/server/server.go.

    `transport` exists so tests can inject httpx.MockTransport.
    """

    def __init__(
        self,
        base_url: str,
        token: str | None = None,
        timeout: float = 30.0,
        transport: httpx.BaseTransport | None = None,
    ) -> None:
        headers = {"Authorization": f"Bearer {token}"} if token else {}
        self._http = httpx.Client(
            base_url=base_url.rstrip("/"),
            headers=headers,
            timeout=timeout,
            transport=transport,
        )

    def close(self) -> None:
        self._http.close()

    def _get(self, endpoint: str, params: dict[str, Any] | None = None) -> Any:
        # `params` is a dict (not **kwargs) so a query parameter may be called "path".
        query = {k: v for k, v in (params or {}).items() if v is not None}
        try:
            resp = self._http.get(endpoint, params=query)
        except httpx.HTTPError as exc:
            raise CodemapError(f"cannot reach codemap server: {exc}") from exc
        if resp.status_code != 200:
            try:
                detail = resp.json().get("error", resp.text)
            except ValueError:
                detail = resp.text
            raise CodemapError(f"GET {endpoint} -> {resp.status_code}: {detail}")
        return resp.json()

    def health(self) -> bool:
        try:
            return self._get("/api/health").get("status") == "ok"
        except CodemapError:
            return False

    def repo_map(self, refresh: bool = False) -> dict:
        """The full RepoMap: files, graph, hotspots, contributors."""
        return self._get("/api/map", {"refresh": "1" if refresh else None})

    def file(self, path: str) -> dict:
        """One file: content, imports, dependsOn/usedBy, git history."""
        return self._get("/api/file", {"path": path})

    def contributors(self, path: str = "") -> list[dict]:
        """Who changed code under `path` ("" = whole repository)."""
        return self._get("/api/contributors", {"path": path or None})