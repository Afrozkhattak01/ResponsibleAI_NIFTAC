"""Scheduled PII event retention (Backend Schema §5, Security Gate
Checklist: flagged snippets — sensitive by definition — must not be kept
indefinitely). Runs as a background asyncio task for the lifetime of the
app process; at this scale a plain periodic DELETE is simpler than adding
an external scheduler/cron dependency. A very large deployment might prefer
TimescaleDB's drop_chunks() for chunk-level bulk deletion instead of a
row-by-row DELETE, but that's a scale problem this system doesn't have yet.
"""

import asyncio
import logging
from datetime import datetime, timedelta, timezone

from sqlalchemy import delete
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker

from db_models import PiiEvent

logger = logging.getLogger(__name__)

FAILURE_RETRY_SECONDS = 60


async def delete_expired_events(db: AsyncSession, retention_days: int) -> int:
    cutoff = datetime.now(timezone.utc) - timedelta(days=retention_days)
    result = await db.execute(delete(PiiEvent).where(PiiEvent.timestamp < cutoff))
    await db.commit()
    return result.rowcount


async def run_retention_loop(session_factory: async_sessionmaker, interval_seconds: int, retention_days: int) -> None:
    while True:
        sleep_seconds = interval_seconds
        try:
            async with session_factory() as db:
                deleted = await delete_expired_events(db, retention_days)
                if deleted:
                    logger.info("retention sweep: deleted %d expired pii_events row(s)", deleted)
        except asyncio.CancelledError:
            raise
        except Exception:
            # A failed sweep (typically the database still starting) retries
            # soon instead of waiting out a full interval, which defaults to 24h.
            logger.exception("retention sweep failed, retrying in %ds", FAILURE_RETRY_SECONDS)
            sleep_seconds = min(interval_seconds, FAILURE_RETRY_SECONDS)

        await asyncio.sleep(sleep_seconds)
