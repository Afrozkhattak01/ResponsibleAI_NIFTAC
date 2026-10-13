import socket
from unittest.mock import AsyncMock, patch

import alerts
from config import settings

from tests.test_pii_events import register_agent

EVENT = {
    "id": "11111111-1111-1111-1111-111111111111",
    "timestamp": "2026-10-13T08:00:00+00:00",
    "pc_name": "PC-ENG-014",
    "source": "browser_extension",
    "ai_tool": "ChatGPT",
    "category": "personnel_name",
    "flagged_snippet": "performance review for Jane Doe",
    "severity": "high",
    "detection_stage": "stage1",
}


def test_alert_leaves_out_the_flagged_text_by_default(monkeypatch):
    monkeypatch.setattr(settings, "alert_include_snippet", False)
    alert = alerts.build_alert(EVENT, "Engineering")
    assert "flagged_snippet" not in alert
    assert "Jane Doe" not in alert["text"]
    assert alert["text"].startswith("[HIGH] personnel name detected on PC-ENG-014 (Engineering) in ChatGPT")


def test_alert_includes_flagged_text_when_enabled(monkeypatch):
    monkeypatch.setattr(settings, "alert_include_snippet", True)
    assert alerts.build_alert(EVENT, None)["flagged_snippet"] == EVENT["flagged_snippet"]


def test_alert_for_unassigned_endpoint_says_so_and_links_dashboard(monkeypatch):
    monkeypatch.setattr(settings, "dashboard_url", "https://monitor.example/")
    alert = alerts.build_alert(EVENT, None)
    assert "(Unassigned endpoint)" in alert["text"]
    assert alert["dashboard_url"] == "https://monitor.example/pii"


def test_syslog_message_is_rfc5424_with_severity_priority():
    message = alerts.format_syslog(alerts.build_alert(EVENT, "Engineering"), hostname="api").decode()
    # facility local0 (16) * 8 + severity 3 (error) for a high finding
    assert message.startswith("<131>1 ")
    assert " api ai-usage-monitor - pii-event - [HIGH]" in message


async def test_dispatch_sends_to_org_and_department_webhooks_and_syslog(monkeypatch):
    monkeypatch.setattr(settings, "alert_webhook_url", "https://org.example/hook")
    monkeypatch.setattr(settings, "alert_syslog_host", "127.0.0.1")
    with patch("alerts._post_json", new=AsyncMock()) as post, patch("alerts._send_syslog") as syslog:
        await alerts.dispatch(EVENT, "Engineering", "https://dept.example/hook")

    assert [c.args[0] for c in post.await_args_list] == ["https://org.example/hook", "https://dept.example/hook"]
    assert syslog.call_count == 1


async def test_dispatch_sends_once_when_both_webhooks_are_the_same(monkeypatch):
    monkeypatch.setattr(settings, "alert_webhook_url", "https://same.example/hook")
    with patch("alerts._post_json", new=AsyncMock()) as post:
        await alerts.dispatch(EVENT, "Engineering", "https://same.example/hook")
    assert post.await_count == 1


async def test_dispatch_survives_a_failing_webhook(monkeypatch):
    monkeypatch.setattr(settings, "alert_webhook_url", "https://down.example/hook")
    monkeypatch.setattr(settings, "alert_syslog_host", "127.0.0.1")
    with patch("alerts._post_json", new=AsyncMock(side_effect=RuntimeError("down"))), \
            patch("alerts._send_syslog") as syslog:
        await alerts.dispatch(EVENT, None, None)  # must not raise
    assert syslog.call_count == 1


async def test_dispatch_with_no_channels_configured_does_nothing(monkeypatch):
    monkeypatch.setattr(settings, "alert_webhook_url", "")
    monkeypatch.setattr(settings, "alert_syslog_host", "")
    with patch("alerts._post_json", new=AsyncMock()) as post:
        await alerts.dispatch(EVENT, None, None)
    post.assert_not_awaited()


async def test_syslog_is_delivered_over_udp(monkeypatch):
    receiver = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    receiver.bind(("127.0.0.1", 0))
    receiver.settimeout(2)
    monkeypatch.setattr(settings, "alert_webhook_url", "")
    monkeypatch.setattr(settings, "alert_syslog_host", "127.0.0.1")
    monkeypatch.setattr(settings, "alert_syslog_port", receiver.getsockname()[1])
    try:
        await alerts.dispatch(EVENT, "Engineering", None)
        data, _ = receiver.recvfrom(65535)
    finally:
        receiver.close()
    assert b"pii-event" in data and b"PC-ENG-014" in data


async def test_new_finding_is_dispatched_with_its_department_webhook(client, admin_headers, department):
    await client.patch(
        f"/api/v1/departments/{department.id}",
        json={"alert_webhook_url": "https://dept.example/hook"},
        headers=admin_headers,
    )
    _endpoint_id, headers = await register_agent(client, department_id=department.id)

    with patch("alerts.dispatch", new=AsyncMock()) as dispatch:
        resp = await client.post(
            "/api/v1/events/pii",
            json={
                "source": "browser_extension", "category": "personnel_name", "flagged_snippet": "Jane Doe",
                "severity": "high", "detection_stage": "stage1", "ai_tool": "ChatGPT",
            },
            headers=headers,
        )

    assert resp.status_code == 200
    event, department_name, webhook = dispatch.await_args.args
    assert event["ai_tool"] == "ChatGPT"
    assert department_name == department.name
    assert webhook == "https://dept.example/hook"
