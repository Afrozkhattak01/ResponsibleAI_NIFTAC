"""Outbound alerts for new PII findings.

The dashboard's WebSocket feed only reaches an admin who has the PII board
open. This module pushes each finding to channels that reach people when
nobody is looking:

- an organization-wide webhook (ALERT_WEBHOOK_URL), which receives every
  finding, including those from endpoints with no department yet;
- an optional per-department webhook (departments.alert_webhook_url), which
  receives only that department's findings;
- syslog over UDP (ALERT_SYSLOG_HOST / ALERT_SYSLOG_PORT), RFC 5424, for a
  SIEM.

Webhook bodies are plain JSON with a top-level "text" field, so a Slack
incoming webhook or a Teams "Workflows" webhook can post them as-is.

The flagged text itself is sensitive, so it is left out of every alert
unless ALERT_INCLUDE_SNIPPET is set; the alert links to the dashboard
instead. Delivery is best effort: a failing channel is logged and never
affects ingestion.
"""

import json
import logging
import socket
from datetime import datetime, timezone

import httpx

from config import settings

logger = logging.getLogger(__name__)

WEBHOOK_TIMEOUT_SECONDS = 5.0

# RFC 5424 severity per finding severity; facility local0 (16).
_SYSLOG_FACILITY = 16
_SYSLOG_SEVERITY = {"critical": 2, "high": 3, "medium": 4}


def build_alert(event: dict, department_name: str | None) -> dict:
    """The JSON body sent to every webhook, and the data for syslog."""
    scope = department_name or "Unassigned endpoint"
    tool = event.get("ai_tool") or "an AI tool"
    text = (
        f"[{event['severity'].upper()}] {event['category'].replace('_', ' ')} detected on "
        f"{event.get('pc_name') or 'unknown PC'} ({scope}) in {tool}"
    )
    alert = {
        "text": text,
        "event_id": event["id"],
        "timestamp": event["timestamp"],
        "pc_name": event.get("pc_name"),
        "department": department_name,
        "ai_tool": event.get("ai_tool"),
        "category": event["category"],
        "severity": event["severity"],
        "detection_stage": event["detection_stage"],
        "source": event["source"],
    }
    if settings.dashboard_url:
        alert["dashboard_url"] = f"{settings.dashboard_url.rstrip('/')}/pii"
        alert["text"] += f" · {alert['dashboard_url']}"
    if settings.alert_include_snippet:
        alert["flagged_snippet"] = event["flagged_snippet"]
    return alert


def format_syslog(alert: dict, hostname: str | None = None) -> bytes:
    """One RFC 5424 message: <PRI>1 TIMESTAMP HOST APP - MSGID - MSG."""
    pri = _SYSLOG_FACILITY * 8 + _SYSLOG_SEVERITY.get(alert["severity"], 4)
    stamp = datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")
    host = hostname or socket.gethostname() or "-"
    body = json.dumps({k: v for k, v in alert.items() if k != "text"}, separators=(",", ":"))
    return f"<{pri}>1 {stamp} {host} ai-usage-monitor - pii-event - {alert['text']} {body}".encode()


async def _post_json(url: str, body: dict) -> None:
    async with httpx.AsyncClient(timeout=WEBHOOK_TIMEOUT_SECONDS) as client:
        resp = await client.post(url, json=body)
        resp.raise_for_status()


def _send_syslog(host: str, port: int, message: bytes) -> None:
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        sock.sendto(message, (host, port))


async def dispatch(event: dict, department_name: str | None, department_webhook_url: str | None) -> None:
    """Send one finding to every configured channel. Never raises."""
    alert = build_alert(event, department_name)

    webhooks = [u for u in (settings.alert_webhook_url, department_webhook_url) if u]
    for url in dict.fromkeys(webhooks):  # same URL configured twice: send once
        try:
            await _post_json(url, alert)
        except Exception:  # a broken channel must not affect ingestion
            logger.exception("alert webhook delivery failed for event %s", event["id"])

    if settings.alert_syslog_host:
        try:
            _send_syslog(settings.alert_syslog_host, settings.alert_syslog_port, format_syslog(alert))
        except Exception:
            logger.exception("alert syslog delivery failed for event %s", event["id"])
