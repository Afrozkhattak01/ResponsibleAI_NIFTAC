"""Scheduled Insight bulletin generation (PRD §6.6, App Flow §3.2's
periodic bulletins — distinct from insight_llm.explain_snippet's on-demand
single-alert explanation). Runs as a background asyncio task alongside the
retention sweep (see main.py's lifespan).

Each sweep looks back over a fixed period and, for every department with at
least one flagged event in that window plus one organization-wide scope,
asks the Insight LLM to narrate the aggregate category/severity counts —
never raw flagged_snippet text, so this path carries no prompt-injection
surface at all (see insight_llm.generate_bulletin). A department with no
flagged activity in the period is skipped rather than given an empty
bulletin.
"""

import asyncio
import logging
from collections import Counter
from datetime import datetime, timedelta, timezone

from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from db_models import Department, InsightBulletin, PiiEvent
from insight_llm import InsightLLMError, generate_bulletin

logger = logging.getLogger(__name__)

FAILURE_RETRY_SECONDS = 60


async def _scope_counts(db: AsyncSession, department_id, period_start: datetime, period_end: datetime):
    stmt = select(PiiEvent.category, PiiEvent.severity).where(
        PiiEvent.timestamp >= period_start, PiiEvent.timestamp < period_end
    )
    if department_id is not None:
        stmt = stmt.where(PiiEvent.department_id == department_id)
    rows = (await db.execute(stmt)).all()
    return Counter(r[0] for r in rows), Counter(r[1] for r in rows)


async def generate_due_bulletins(db: AsyncSession, period_hours: int) -> int:
    period_end = datetime.now(timezone.utc)
    period_start = period_end - timedelta(hours=period_hours)

    departments = (await db.execute(select(Department))).scalars().all()
    scopes = [(d.id, d.name) for d in departments] + [(None, None)]  # None = organization-wide

    written = 0
    for department_id, department_name in scopes:
        category_counts, severity_counts = await _scope_counts(db, department_id, period_start, period_end)
        if not category_counts:
            continue  # nothing flagged in this scope this period

        try:
            summary = await generate_bulletin(
                dict(category_counts), dict(severity_counts), department_name, period_hours=period_hours
            )
        except InsightLLMError:
            logger.exception("bulletin generation failed for department_id=%s, skipping this scope", department_id)
            continue

        db.add(
            InsightBulletin(
                department_id=department_id,
                summary_text=summary,
                period_start=period_start,
                period_end=period_end,
            )
        )
        written += 1

    await db.commit()
    return written


async def run_bulletin_loop(session_factory: async_sessionmaker, interval_seconds: int, period_hours: int) -> None:
    while True:
        sleep_seconds = interval_seconds
        try:
            async with session_factory() as db:
                written = await generate_due_bulletins(db, period_hours)
                if written:
                    logger.info("bulletin sweep: wrote %d bulletin(s)", written)
        except asyncio.CancelledError:
            raise
        except Exception:
            # A failed sweep (typically the database still starting) retries
            # soon instead of waiting out a full interval, which defaults to 24h.
            logger.exception("bulletin sweep failed, retrying in %ds", FAILURE_RETRY_SECONDS)
            sleep_seconds = min(interval_seconds, FAILURE_RETRY_SECONDS)

        await asyncio.sleep(sleep_seconds)
