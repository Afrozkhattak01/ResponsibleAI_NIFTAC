import asyncio
import logging
from contextlib import asynccontextmanager
from pathlib import Path

from fastapi import FastAPI
from fastapi.responses import FileResponse
from slowapi import Limiter, _rate_limit_exceeded_handler
from slowapi.errors import RateLimitExceeded
from slowapi.middleware import SlowAPIMiddleware
from slowapi.util import get_remote_address

from bulletins import run_bulletin_loop
from config import insecure_settings, settings
from db import async_session
from retention import run_retention_loop
from routers import (
    admin,
    admins,
    agent,
    config,
    dashboard,
    departments,
    discovery,
    gazetteer,
    pii_events,
    structured_id_patterns,
    ws,
)

logger = logging.getLogger(__name__)


@asynccontextmanager
async def lifespan(_app: FastAPI):
    problems = insecure_settings(settings)
    if problems and not settings.allow_insecure_defaults:
        raise RuntimeError(
            "Refusing to start with insecure settings: " + "; ".join(problems)
            + ". Set them in .env (ALLOW_INSECURE_DEFAULTS=true is for local testing only)."
        )

    tasks = [
        asyncio.create_task(
            run_retention_loop(
                async_session, settings.pii_retention_sweep_interval_seconds, settings.pii_retention_days
            )
        ),
        asyncio.create_task(
            run_bulletin_loop(async_session, settings.bulletin_sweep_interval_seconds, settings.bulletin_period_hours)
        ),
    ]
    yield
    for task in tasks:
        task.cancel()
    for task in tasks:
        try:
            await task
        except asyncio.CancelledError:
            pass


# Security Gate Checklist: "ingestion and dashboard APIs are rate-limited
# per endpoint/session to reduce abuse/DoS surface." A single generous
# per-IP default covers every route uniformly at this scale — the admin
# server sits behind Caddy, and 100 endpoints checking in periodically
# plus occasional bursts of flagged events comfortably fit under it.
limiter = Limiter(key_func=get_remote_address, default_limits=["120/minute"])

app = FastAPI(title="AI Usage & Organizational Data Leakage Monitoring System", lifespan=lifespan)
app.state.limiter = limiter
app.add_exception_handler(RateLimitExceeded, _rate_limit_exceeded_handler)
app.add_middleware(SlowAPIMiddleware)

for router in (
    admin,
    admins,
    agent,
    config,
    dashboard,
    departments,
    discovery,
    gazetteer,
    pii_events,
    structured_id_patterns,
    ws,
):
    app.include_router(router.router, prefix="/api/v1")


@app.get("/api/v1/health")
async def health():
    return {"status": "ok"}


_dashboard_dist = Path(__file__).resolve().parent.parent / "dashboard" / "dist"
if _dashboard_dist.exists():

    _dashboard_dist_resolved = _dashboard_dist.resolve()

    @app.get("/{full_path:path}")
    async def serve_dashboard(full_path: str):
        # Serves the React Router SPA: real built assets (JS/CSS/icons) are
        # returned as-is; any other path (e.g. /discovery, /profiles/<id>)
        # falls back to index.html so client-side routing can handle it —
        # otherwise a direct navigation or refresh on a sub-route 404s.
        candidate = (_dashboard_dist / full_path).resolve()
        is_within_dist = candidate == _dashboard_dist_resolved or _dashboard_dist_resolved in candidate.parents
        if full_path and is_within_dist and candidate.is_file():
            return FileResponse(candidate)
        return FileResponse(_dashboard_dist / "index.html")
