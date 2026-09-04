import asyncio
from datetime import datetime, timedelta, timezone
from unittest.mock import AsyncMock, patch

from sqlalchemy import select

from bulletins import generate_due_bulletins, run_bulletin_loop
from db import async_session
from db_models import InsightBulletin, PiiEvent
from insight_llm import InsightLLMError

# Every DB interaction in this file uses a fresh async_session() rather than
# the db_session fixture, and only reads already-loaded attributes off the
# department fixture (never re-queries through it). Reusing db_session for
# further work right after the department fixture's own commit+refresh
# reproducibly breaks the underlying asyncpg connection on Windows
# (InterfaceError: "another operation is in progress" / "attached to a
# different loop") — a ProactorEventLoop teardown/handoff race, confirmed
# via isolated repro to be unrelated to this module's own logic. Production
# code is unaffected: FastAPI request handlers and the scheduler loops each
# get their own short-lived session, the same pattern used here.


def _event(*, department_id=None, hours_old: int = 1, category: str = "semantic", severity: str = "medium"):
    return PiiEvent(
        source="local_agent",
        department_id=department_id,
        category=category,
        flagged_snippet="flagged text",
        severity=severity,
        detection_stage="stage1",
        timestamp=datetime.now(timezone.utc) - timedelta(hours=hours_old),
    )


async def _seed(*events):
    async with async_session() as db:
        for event in events:
            db.add(event)
        await db.commit()


async def _all_bulletins():
    async with async_session() as db:
        return (await db.execute(select(InsightBulletin))).scalars().all()


async def test_generate_due_bulletins_writes_one_for_department_and_one_org_wide(department):
    await _seed(_event(department_id=department.id))

    with patch("bulletins.generate_bulletin", new=AsyncMock(return_value="Summary text")) as mocked:
        async with async_session() as db:
            written = await generate_due_bulletins(db, period_hours=24)

    assert written == 2  # the department scope, plus the organization-wide scope
    assert mocked.await_count == 2

    bulletins = await _all_bulletins()
    scopes = {b.department_id for b in bulletins}
    assert department.id in scopes
    assert None in scopes


async def test_generate_due_bulletins_skips_scopes_with_no_activity(department):
    with patch("bulletins.generate_bulletin", new=AsyncMock(return_value="Summary text")) as mocked:
        async with async_session() as db:
            written = await generate_due_bulletins(db, period_hours=24)

    assert written == 0
    mocked.assert_not_called()
    assert await _all_bulletins() == []


async def test_generate_due_bulletins_ignores_events_outside_the_period(department):
    await _seed(_event(department_id=department.id, hours_old=48))

    with patch("bulletins.generate_bulletin", new=AsyncMock(return_value="Summary text")):
        async with async_session() as db:
            written = await generate_due_bulletins(db, period_hours=24)

    assert written == 0


async def test_generate_due_bulletins_passes_aggregate_counts_not_raw_snippets(department):
    await _seed(
        _event(department_id=department.id, category="personnel_name", severity="high"),
        _event(department_id=department.id, category="personnel_name", severity="high"),
        _event(department_id=department.id, category="semantic", severity="medium"),
    )

    with patch("bulletins.generate_bulletin", new=AsyncMock(return_value="Summary text")) as mocked:
        async with async_session() as db:
            await generate_due_bulletins(db, period_hours=24)

    call_args_list = mocked.await_args_list
    dept_call = next(c for c in call_args_list if c.args[2] == department.name)
    category_counts, severity_counts, _ = dept_call.args
    assert category_counts == {"personnel_name": 2, "semantic": 1}
    assert severity_counts == {"high": 2, "medium": 1}


async def test_generate_due_bulletins_skips_scope_when_llm_fails_but_continues_others(department):
    await _seed(_event(department_id=department.id))

    with patch("bulletins.generate_bulletin", new=AsyncMock(side_effect=InsightLLMError("down"))):
        async with async_session() as db:
            written = await generate_due_bulletins(db, period_hours=24)

    assert written == 0
    assert await _all_bulletins() == []


async def test_run_bulletin_loop_sweeps_then_sleeps(department):
    await _seed(_event(department_id=department.id))

    with patch("bulletins.generate_bulletin", new=AsyncMock(return_value="Summary text")):
        task = asyncio.create_task(run_bulletin_loop(async_session, interval_seconds=3600, period_hours=24))
        await asyncio.sleep(0.2)
        task.cancel()
        try:
            await task
        except asyncio.CancelledError:
            pass

    bulletins = await _all_bulletins()
    assert len(bulletins) == 2
