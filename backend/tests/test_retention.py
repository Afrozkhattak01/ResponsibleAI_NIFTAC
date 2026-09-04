import asyncio
from datetime import datetime, timedelta, timezone

from sqlalchemy import select

from db import async_session
from db_models import PiiEvent
from retention import delete_expired_events, run_retention_loop


def _event(*, days_old: int, snippet: str = "flagged text"):
    return PiiEvent(
        source="local_agent",
        category="semantic",
        flagged_snippet=snippet,
        severity="medium",
        detection_stage="stage1",
        timestamp=datetime.now(timezone.utc) - timedelta(days=days_old),
    )


async def _remaining_events():
    # A fresh session, not the one that ran the write under test: reusing
    # the same AsyncSession for a SELECT immediately after a DELETE+commit
    # triggers a Windows-specific asyncpg/ProactorEventLoop teardown bug
    # (confirmed via isolated repro — the DELETE itself is unaffected).
    # Production code never hits this: run_retention_loop already opens its
    # own short-lived session per sweep, same as this helper does.
    async with async_session() as verify:
        return (await verify.execute(select(PiiEvent))).scalars().all()


async def test_delete_expired_events_removes_rows_older_than_retention(db_session):
    db_session.add(_event(days_old=200, snippet="old"))
    db_session.add(_event(days_old=1, snippet="recent"))
    await db_session.commit()

    deleted = await delete_expired_events(db_session, retention_days=90)

    assert deleted == 1
    remaining = await _remaining_events()
    assert len(remaining) == 1
    assert remaining[0].flagged_snippet == "recent"


async def test_delete_expired_events_keeps_rows_within_retention(db_session):
    db_session.add(_event(days_old=10))
    db_session.add(_event(days_old=89))
    await db_session.commit()

    deleted = await delete_expired_events(db_session, retention_days=90)

    assert deleted == 0
    remaining = await _remaining_events()
    assert len(remaining) == 2


async def test_delete_expired_events_returns_zero_when_no_events_exist(db_session):
    deleted = await delete_expired_events(db_session, retention_days=90)
    assert deleted == 0


async def test_run_retention_loop_sweeps_then_sleeps(db_session):
    # Proves one lap of the loop actually calls delete_expired_events (an
    # expired row is gone) before it blocks on the next interval's sleep —
    # without this, a bug that skipped the sweep entirely would still pass
    # a "does it start" smoke test. Uses the real session factory (not the
    # db_session fixture) since the loop opens and closes its own session
    # each lap, same as it does in production.
    db_session.add(_event(days_old=200, snippet="old"))
    await db_session.commit()

    task = asyncio.create_task(run_retention_loop(async_session, interval_seconds=3600, retention_days=90))
    await asyncio.sleep(0.2)
    task.cancel()
    try:
        await task
    except asyncio.CancelledError:
        pass

    remaining = await _remaining_events()
    assert len(remaining) == 0
