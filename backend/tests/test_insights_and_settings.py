from datetime import datetime, timezone

from config import Settings, insecure_settings
from db import async_session
from db_models import InsightBulletin


async def _bulletin(department_id, text):
    async with async_session() as db:
        db.add(InsightBulletin(department_id=department_id, summary_text=text, period_end=datetime.now(timezone.utc)))
        await db.commit()


async def test_department_admin_sees_only_their_department_bulletins(
    client, admin_headers, department_admin_headers, department
):
    await _bulletin(department.id, "department summary")
    await _bulletin(None, "organization-wide summary")

    mine = (await client.get("/api/v1/insights", headers=department_admin_headers)).json()
    everything = (await client.get("/api/v1/insights", headers=admin_headers)).json()

    assert [b["summary_text"] for b in mine] == ["department summary"]
    assert {b["summary_text"] for b in everything} == {"department summary", "organization-wide summary"}


def test_insecure_settings_flags_placeholders_and_short_secrets():
    problems = insecure_settings(Settings(jwt_secret="change-me-to-a-long-random-string", enrollment_key="short"))
    assert len(problems) == 2
    assert "JWT_SECRET" in problems[0] and "ENROLLMENT_KEY" in problems[1]


def test_insecure_settings_accepts_long_random_secrets():
    assert insecure_settings(Settings(jwt_secret="x" * 40, enrollment_key="y" * 40)) == []
