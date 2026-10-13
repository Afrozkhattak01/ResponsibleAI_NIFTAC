from unittest.mock import AsyncMock, patch

from config import settings


async def register_agent(client, pc_name="PC-ENG-014", department_id=None):
    resp = await client.post(
        "/api/v1/agent/register",
        json={
            "enrollment_key": settings.enrollment_key,
            "pc_name": pc_name,
            "os": "windows",
            "department_id": str(department_id) if department_id else None,
        },
    )
    body = resp.json()
    return body["endpoint_id"], {"Authorization": f"Bearer {body['agent_token']}"}


async def test_submit_pii_event_requires_agent_auth(client):
    resp = await client.post(
        "/api/v1/events/pii",
        json={
            "source": "local_agent", "category": "personnel_name", "flagged_snippet": "Jane Doe",
            "severity": "high", "detection_stage": "stage1",
        },
    )
    assert resp.status_code == 401


async def test_submit_pii_event_denormalizes_department(client, admin_headers, department):
    _endpoint_id, headers = await register_agent(client, department_id=department.id)
    resp = await client.post(
        "/api/v1/events/pii",
        json={
            "source": "local_agent", "category": "personnel_name", "flagged_snippet": "Jane Doe",
            "severity": "high", "detection_stage": "stage1",
        },
        headers=headers,
    )
    assert resp.status_code == 200

    board = await client.get("/api/v1/events/pii", params={"department_id": str(department.id)}, headers=admin_headers)
    events = board.json()
    assert len(events) == 1
    assert events[0]["department_id"] == str(department.id)
    assert events[0]["flagged_snippet"] == "Jane Doe"


async def test_submit_pii_event_rejects_invalid_severity(client):
    _endpoint_id, headers = await register_agent(client)
    resp = await client.post(
        "/api/v1/events/pii",
        json={
            "source": "local_agent", "category": "personnel_name", "flagged_snippet": "Jane Doe",
            "severity": "catastrophic", "detection_stage": "stage1",
        },
        headers=headers,
    )
    assert resp.status_code == 422


async def test_events_board_filters_by_severity(client, admin_headers):
    _endpoint_id, headers = await register_agent(client)
    await client.post(
        "/api/v1/events/pii",
        json={"source": "local_agent", "category": "personnel_name", "flagged_snippet": "A", "severity": "critical", "detection_stage": "stage1"},
        headers=headers,
    )
    await client.post(
        "/api/v1/events/pii",
        json={"source": "browser_extension", "category": "semantic", "flagged_snippet": "B", "severity": "medium", "detection_stage": "stage2"},
        headers=headers,
    )

    resp = await client.get("/api/v1/events/pii", params={"severity": "critical"}, headers=admin_headers)
    events = resp.json()
    assert len(events) == 1
    assert events[0]["severity"] == "critical"


async def test_review_event_marks_reviewed_and_false_positive(client, admin_headers):
    _endpoint_id, headers = await register_agent(client)
    await client.post(
        "/api/v1/events/pii",
        json={"source": "local_agent", "category": "structured_id", "flagged_snippet": "12345-1234567-1", "severity": "high", "detection_stage": "stage1"},
        headers=headers,
    )
    board = await client.get("/api/v1/events/pii", headers=admin_headers)
    event_id = board.json()[0]["id"]

    resp = await client.patch(
        f"/api/v1/events/pii/{event_id}/review", json={"reviewed": True, "false_positive": True}, headers=admin_headers
    )
    assert resp.status_code == 200
    assert resp.json()["reviewed"] is True
    assert resp.json()["false_positive"] is True


async def test_department_admin_cannot_review_another_departments_event(client, admin_headers, department_admin_headers):
    _endpoint_id, headers = await register_agent(client)  # no department
    await client.post(
        "/api/v1/events/pii",
        json={"source": "local_agent", "category": "personnel_name", "flagged_snippet": "X", "severity": "high", "detection_stage": "stage1"},
        headers=headers,
    )
    board = await client.get("/api/v1/events/pii", headers=admin_headers)
    event_id = board.json()[0]["id"]

    resp = await client.patch(
        f"/api/v1/events/pii/{event_id}/review", json={"reviewed": True}, headers=department_admin_headers
    )
    assert resp.status_code == 403


async def test_explain_generates_and_caches_result(client, admin_headers):
    _endpoint_id, headers = await register_agent(client)
    await client.post(
        "/api/v1/events/pii",
        json={"source": "local_agent", "category": "semantic", "flagged_snippet": "the Q3 roadmap details", "severity": "medium", "detection_stage": "stage2"},
        headers=headers,
    )
    board = await client.get("/api/v1/events/pii", headers=admin_headers)
    event_id = board.json()[0]["id"]

    fake_result = {"context": "Discusses a product roadmap.", "intent": "May be seeking planning help.", "sentiment": "curious"}
    with patch("routers.pii_events.explain_snippet", new=AsyncMock(return_value=fake_result)) as mocked:
        first = await client.post(f"/api/v1/events/pii/{event_id}/explain", headers=admin_headers)
        assert first.status_code == 200
        body = first.json()
        assert body["explanation_context"] == fake_result["context"]
        assert "AI-generated interpretation" in body["disclaimer"]

        second = await client.post(f"/api/v1/events/pii/{event_id}/explain", headers=admin_headers)
        assert second.status_code == 200
        assert second.json()["explanation_context"] == fake_result["context"]

    mocked.assert_called_once()  # second call served from cache, LLM not called again


async def test_explain_returns_503_when_llm_unavailable(client, admin_headers):
    _endpoint_id, headers = await register_agent(client)
    await client.post(
        "/api/v1/events/pii",
        json={"source": "local_agent", "category": "semantic", "flagged_snippet": "details", "severity": "medium", "detection_stage": "stage2"},
        headers=headers,
    )
    board = await client.get("/api/v1/events/pii", headers=admin_headers)
    event_id = board.json()[0]["id"]

    from insight_llm import InsightLLMError

    with patch("routers.pii_events.explain_snippet", new=AsyncMock(side_effect=InsightLLMError("down"))):
        resp = await client.post(f"/api/v1/events/pii/{event_id}/explain", headers=admin_headers)
    assert resp.status_code == 503


async def test_export_csv_returns_attachment(client, admin_headers):
    _endpoint_id, headers = await register_agent(client)
    await client.post(
        "/api/v1/events/pii",
        json={"source": "local_agent", "category": "personnel_name", "flagged_snippet": "Jane Doe", "severity": "high", "detection_stage": "stage1"},
        headers=headers,
    )
    resp = await client.get("/api/v1/events/pii/export", headers=admin_headers)
    assert resp.status_code == 200
    assert resp.headers["content-type"].startswith("text/csv")
    assert "Jane Doe" in resp.text
    assert "attachment" in resp.headers["content-disposition"]


async def test_submitted_ai_tool_name_is_shown_when_no_catalog_entry_matches(client, admin_headers):
    # Browser events carry no fingerprint, only the tool name the extension
    # identified from the site's domain.
    _endpoint_id, headers = await register_agent(client)
    resp = await client.post(
        "/api/v1/events/pii",
        json={
            "source": "browser_extension", "category": "personnel_name", "flagged_snippet": "Jane Doe",
            "severity": "high", "detection_stage": "stage1", "ai_tool": "ChatGPT",
        },
        headers=headers,
    )
    assert resp.status_code == 200

    events = (await client.get("/api/v1/events/pii", headers=admin_headers)).json()
    assert events[0]["ai_tool"] == "ChatGPT"

    export = await client.get("/api/v1/events/pii/export", headers=admin_headers)
    assert "ChatGPT" in export.text


async def test_live_broadcast_uses_tool_name_not_fingerprint(client):
    _endpoint_id, headers = await register_agent(client)
    await client.post(
        "/api/v1/catalog/classify",
        json={"fingerprint": "abc123", "fingerprint_type": "binary_hash", "is_ai_product": True,
              "product_name_guess": "Cursor"},
        headers=headers,
    )

    with patch("routers.pii_events.manager.broadcast", new=AsyncMock()) as broadcast:
        await client.post(
            "/api/v1/events/pii",
            json={
                "source": "local_agent", "fingerprint": "abc123", "category": "personnel_name",
                "flagged_snippet": "Jane Doe", "severity": "high", "detection_stage": "stage1",
            },
            headers=headers,
        )

    assert broadcast.await_args.args[0]["ai_tool"] == "Cursor"
