"""FastAPI front end. Run with:  python -m codemap_ai serve"""

from __future__ import annotations

import dataclasses
import secrets

from fastapi import Depends, FastAPI, Header, HTTPException
from pydantic import BaseModel, Field

from .client import CodemapError
from .retrieval import Hit
from .service import Service


class SearchRequest(BaseModel):
    query: str = Field(min_length=1, max_length=2000)
    k: int = Field(default=8, ge=1, le=50)
    mode: str = Field(default="hybrid", pattern="^(bm25|dense|hybrid)$")


class AskRequest(BaseModel):
    question: str = Field(min_length=1, max_length=2000)


def _hit_json(h: Hit) -> dict:
    c = h.chunk
    return {
        "label": c.label,
        "path": c.path,
        "start_line": c.start_line,
        "end_line": c.end_line,
        "kind": c.kind,
        "score": h.score,
        "ranks": h.ranks,
        "text": c.text,
    }


def create_app(service: Service, token: str | None = None) -> FastAPI:
    app = FastAPI(title="codemap-ai", version="0.1.0")

    def require_token(authorization: str | None = Header(default=None)) -> None:
        if not token:
            return
        expected = f"Bearer {token}"
        if not authorization or not secrets.compare_digest(authorization, expected):
            raise HTTPException(status_code=401, detail="missing or invalid token")

    guard = [Depends(require_token)]

    @app.get("/health")
    def health() -> dict:
        return {"status": "ok"}

    @app.get("/status", dependencies=guard)
    def status() -> dict:
        return service.status()

    @app.post("/index", dependencies=guard)
    def index() -> dict:
        try:
            return service.index()
        except CodemapError as exc:
            raise HTTPException(status_code=502, detail=str(exc)) from exc

    @app.post("/search", dependencies=guard)
    def search(req: SearchRequest) -> dict:
        try:
            hits = service.search(req.query, k=req.k, mode=req.mode)
        except CodemapError as exc:
            raise HTTPException(status_code=502, detail=str(exc)) from exc
        return {"query": req.query, "hits": [_hit_json(h) for h in hits]}

    @app.post("/ask", dependencies=guard)
    def ask(req: AskRequest) -> dict:
        try:
            answer = service.ask(req.question)
        except CodemapError as exc:
            raise HTTPException(status_code=502, detail=str(exc)) from exc
        return dataclasses.asdict(answer)

    return app