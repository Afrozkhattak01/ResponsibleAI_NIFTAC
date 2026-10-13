import csv
import io
from datetime import datetime, timezone

from fastapi import APIRouter, BackgroundTasks, Depends, HTTPException, Query, status
from fastapi.responses import StreamingResponse
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

import alerts
from auth import AuthContext, check_department_scope, require_admin, require_agent, resolve_department_scope
from db import get_db
from db_models import AIProductCatalog, Department, Endpoint, PiiEvent
from insight_llm import InsightLLMError, explain_snippet
from models import PiiEventExplainResponse, PiiEventOut, PiiEventRequest, PiiEventReviewRequest
from ws_manager import manager

router = APIRouter(tags=["pii_events"])


def _serialize(event: PiiEvent, pc_name: str | None, ai_tool: str | None) -> dict:
    return {
        "id": str(event.id),
        "endpoint_id": str(event.endpoint_id) if event.endpoint_id else None,
        "pc_name": pc_name,
        "department_id": str(event.department_id) if event.department_id else None,
        "source": event.source,
        # The catalog's name wins when the event resolved to a catalog entry;
        # otherwise fall back to the name the capture source reported.
        "ai_tool": ai_tool or event.ai_tool,
        "category": event.category,
        "flagged_snippet": event.flagged_snippet,
        "severity": event.severity,
        "detection_stage": event.detection_stage,
        "confidence": event.confidence,
        "timestamp": event.timestamp.isoformat(),
        "reviewed": event.reviewed,
        "false_positive": event.false_positive,
    }


@router.post("/events/pii")
async def submit_pii_event(
    payload: PiiEventRequest,
    background_tasks: BackgroundTasks,
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    catalog_id = None
    catalog_tool_name = None
    if payload.fingerprint:
        result = await db.execute(
            select(AIProductCatalog.id, AIProductCatalog.product_name_guess).where(
                AIProductCatalog.fingerprint == payload.fingerprint
            )
        )
        row = result.one_or_none()
        if row is not None:
            catalog_id, catalog_tool_name = row

    event = PiiEvent(
        endpoint_id=endpoint.id,
        department_id=endpoint.department_id,  # denormalized at write time (Backend Schema §4.2)
        catalog_id=catalog_id,
        source=payload.source,
        category=payload.category,
        flagged_snippet=payload.flagged_snippet,
        severity=payload.severity,
        detection_stage=payload.detection_stage,
        confidence=payload.confidence,
        ai_tool=payload.ai_tool,
    )
    db.add(event)
    await db.commit()
    await db.refresh(event)

    serialized = _serialize(event, endpoint.pc_name, catalog_tool_name)
    await manager.broadcast(serialized)

    department_name = department_webhook = None
    if endpoint.department_id:
        dept_result = await db.execute(select(Department).where(Department.id == endpoint.department_id))
        dept = dept_result.scalar_one_or_none()
        if dept is not None:
            department_name, department_webhook = dept.name, dept.alert_webhook_url
    # Runs after the response is sent, so a slow webhook never delays the agent.
    background_tasks.add_task(alerts.dispatch, serialized, department_name, department_webhook)
    return {"status": "ok"}


@router.get("/events/pii", response_model=list[PiiEventOut])
async def list_pii_events(
    department_id: str | None = None,
    source: str | None = None,
    category: str | None = None,
    severity: str | None = None,
    q: str | None = Query(default=None, description="search flagged snippet"),
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    scope = resolve_department_scope(ctx, department_id)

    stmt = (
        select(PiiEvent, Endpoint.pc_name, AIProductCatalog.product_name_guess)
        .join(Endpoint, PiiEvent.endpoint_id == Endpoint.id, isouter=True)
        .join(AIProductCatalog, PiiEvent.catalog_id == AIProductCatalog.id, isouter=True)
    )
    if scope:
        stmt = stmt.where(PiiEvent.department_id == scope)
    if source:
        stmt = stmt.where(PiiEvent.source == source)
    if category:
        stmt = stmt.where(PiiEvent.category == category)
    if severity:
        stmt = stmt.where(PiiEvent.severity == severity)
    if q:
        stmt = stmt.where(PiiEvent.flagged_snippet.ilike(f"%{q}%"))
    stmt = stmt.order_by(PiiEvent.timestamp.desc()).limit(500)

    result = await db.execute(stmt)
    return [_serialize(event, pc_name, tool) for event, pc_name, tool in result.all()]


@router.get("/events/pii/export")
async def export_pii_events_csv(
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    scope = resolve_department_scope(ctx, department_id)

    stmt = (
        select(PiiEvent, Endpoint.pc_name, AIProductCatalog.product_name_guess)
        .join(Endpoint, PiiEvent.endpoint_id == Endpoint.id, isouter=True)
        .join(AIProductCatalog, PiiEvent.catalog_id == AIProductCatalog.id, isouter=True)
    )
    if scope:
        stmt = stmt.where(PiiEvent.department_id == scope)
    stmt = stmt.order_by(PiiEvent.timestamp.desc()).limit(5000)
    result = await db.execute(stmt)

    buffer = io.StringIO()
    writer = csv.writer(buffer)
    writer.writerow(
        [
            "timestamp", "pc_name", "source", "ai_tool", "category", "severity",
            "detection_stage", "flagged_snippet", "reviewed", "false_positive",
        ]
    )
    for event, pc_name, catalog_tool_name in result.all():
        writer.writerow(
            [
                event.timestamp.isoformat(),
                pc_name or "",
                event.source,
                catalog_tool_name or event.ai_tool or "",
                event.category,
                event.severity,
                event.detection_stage,
                event.flagged_snippet,
                event.reviewed,
                event.false_positive if event.false_positive is not None else "",
            ]
        )
    buffer.seek(0)

    return StreamingResponse(
        buffer,
        media_type="text/csv",
        headers={"Content-Disposition": f"attachment; filename=pii-events-{datetime.now(timezone.utc).date()}.csv"},
    )


@router.patch("/events/pii/{event_id}/review", response_model=PiiEventOut)
async def review_pii_event(
    event_id: str,
    payload: PiiEventReviewRequest,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(
        select(PiiEvent, Endpoint.pc_name, AIProductCatalog.product_name_guess)
        .join(Endpoint, PiiEvent.endpoint_id == Endpoint.id, isouter=True)
        .join(AIProductCatalog, PiiEvent.catalog_id == AIProductCatalog.id, isouter=True)
        .where(PiiEvent.id == event_id)
    )
    row = result.one_or_none()
    if row is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Event not found")
    event, pc_name, tool = row
    check_department_scope(ctx, event.department_id)

    if payload.reviewed is not None:
        event.reviewed = payload.reviewed
    if payload.false_positive is not None:
        event.false_positive = payload.false_positive
    await db.commit()
    return _serialize(event, pc_name, tool)


@router.post("/events/pii/{event_id}/explain", response_model=PiiEventExplainResponse)
async def explain_pii_event(
    event_id: str,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(select(PiiEvent).where(PiiEvent.id == event_id))
    event = result.scalar_one_or_none()
    if event is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Event not found")
    check_department_scope(ctx, event.department_id)

    if event.explanation_generated_at is not None:
        return PiiEventExplainResponse(
            explanation_context=event.explanation_context,
            explanation_intent=event.explanation_intent,
            explanation_sentiment=event.explanation_sentiment,
            explanation_generated_at=event.explanation_generated_at,
        )

    dept_context = None
    if event.department_id:
        dept_result = await db.execute(select(Department.description).where(Department.id == event.department_id))
        dept_context = dept_result.scalar_one_or_none()

    try:
        explanation = await explain_snippet(event.flagged_snippet, event.category, dept_context)
    except InsightLLMError as exc:
        raise HTTPException(
            status_code=status.HTTP_503_SERVICE_UNAVAILABLE,
            detail=f"Insight LLM is unavailable: {exc}",
        ) from exc

    event.explanation_context = explanation["context"]
    event.explanation_intent = explanation["intent"]
    event.explanation_sentiment = explanation["sentiment"]
    event.explanation_generated_at = datetime.now(timezone.utc)
    await db.commit()

    return PiiEventExplainResponse(
        explanation_context=event.explanation_context,
        explanation_intent=event.explanation_intent,
        explanation_sentiment=event.explanation_sentiment,
        explanation_generated_at=event.explanation_generated_at,
    )
