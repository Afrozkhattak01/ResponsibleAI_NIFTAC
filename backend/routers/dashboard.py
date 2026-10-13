from datetime import datetime, timedelta, timezone

from fastapi import APIRouter, Depends, HTTPException, status
from sqlalchemy import func, select
from sqlalchemy.ext.asyncio import AsyncSession
from sqlalchemy.orm import selectinload

from auth import AuthContext, check_department_scope, require_admin, require_can_configure, resolve_department_scope
from db import get_db
from db_models import (
    AIProductCatalog,
    BrowserCoverage,
    ConfigAuditLog,
    Endpoint,
    EndpointInventory,
    MonitoringConfig,
    PiiEvent,
)
from models import (
    BrowserCoverageIn,
    DiscoveredToolOut,
    DiscoveryStatsEntry,
    EffectiveConfig,
    EndpointDepartmentUpdate,
    EndpointProfile,
    EndpointProfileDetail,
    PiiEventOut,
)

router = APIRouter(tags=["dashboard"])


def _scope_stmt(stmt, ctx: AuthContext, department_id: str | None, column):
    scope = resolve_department_scope(ctx, department_id)
    if scope:
        stmt = stmt.where(column == scope)
    return stmt


@router.get("/endpoints", response_model=list[EndpointProfile])
async def list_endpoints(
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    stmt = select(Endpoint).order_by(Endpoint.pc_name)
    stmt = _scope_stmt(stmt, ctx, department_id, Endpoint.department_id)
    endpoints = (await db.execute(stmt)).scalars().all()

    issue_rows = await db.execute(
        select(BrowserCoverage.endpoint_id, func.count())
        .where(BrowserCoverage.coverage_state != "active")
        .group_by(BrowserCoverage.endpoint_id)
    )
    issues = dict(issue_rows.all())
    return [
        EndpointProfile.model_validate(e).model_copy(update={"coverage_issues": issues.get(e.id, 0)})
        for e in endpoints
    ]


async def effective_config(db: AsyncSession, endpoint: Endpoint) -> EffectiveConfig:
    if endpoint.logged_in_user:
        user_result = await db.execute(
            select(MonitoringConfig).where(
                MonitoringConfig.scope_type == "user", MonitoringConfig.scope_id == endpoint.logged_in_user
            )
        )
        user_cfg = user_result.scalar_one_or_none()
        if user_cfg:
            return EffectiveConfig(
                web_extension_enabled=user_cfg.web_extension_enabled,
                desktop_discovery_enabled=user_cfg.desktop_discovery_enabled,
                desktop_pii_monitoring_enabled=user_cfg.desktop_pii_monitoring_enabled,
                source="person-override",
            )

    if endpoint.department_id:
        dept_result = await db.execute(
            select(MonitoringConfig).where(
                MonitoringConfig.scope_type == "department", MonitoringConfig.scope_id == str(endpoint.department_id)
            )
        )
        dept_cfg = dept_result.scalar_one_or_none()
        if dept_cfg:
            return EffectiveConfig(
                web_extension_enabled=dept_cfg.web_extension_enabled,
                desktop_discovery_enabled=dept_cfg.desktop_discovery_enabled,
                desktop_pii_monitoring_enabled=dept_cfg.desktop_pii_monitoring_enabled,
                source="department-default",
            )

    return EffectiveConfig(
        web_extension_enabled=True, desktop_discovery_enabled=True, desktop_pii_monitoring_enabled=True,
        source="system-default",
    )


@router.get("/endpoints/{endpoint_id}", response_model=EndpointProfileDetail)
async def get_endpoint_profile(
    endpoint_id: str,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(
        select(Endpoint).options(selectinload(Endpoint.pii_events)).where(Endpoint.id == endpoint_id)
    )
    endpoint = result.scalar_one_or_none()
    if endpoint is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Endpoint not found")
    check_department_scope(ctx, endpoint.department_id)

    inv_result = await db.execute(
        select(EndpointInventory, AIProductCatalog)
        .join(AIProductCatalog, EndpointInventory.catalog_id == AIProductCatalog.id)
        .where(EndpointInventory.endpoint_id == endpoint.id, AIProductCatalog.is_ai_product.is_(True))
    )
    tools = [
        DiscoveredToolOut(
            tool_name=cat.product_name_guess or cat.fingerprint,
            tool_category=cat.category,
            source=inv.detection_source,
            admin_reviewed=cat.admin_reviewed,
            first_seen=inv.first_seen,
            last_seen=inv.last_seen,
        )
        for inv, cat in inv_result.all()
    ]

    events_result = await db.execute(
        select(PiiEvent, AIProductCatalog.product_name_guess)
        .join(AIProductCatalog, PiiEvent.catalog_id == AIProductCatalog.id, isouter=True)
        .where(PiiEvent.endpoint_id == endpoint.id)
        .order_by(PiiEvent.timestamp.desc())
        .limit(200)
    )
    events = [
        PiiEventOut(
            id=e.id, endpoint_id=e.endpoint_id, pc_name=endpoint.pc_name, department_id=e.department_id,
            source=e.source, ai_tool=tool or e.ai_tool, category=e.category, flagged_snippet=e.flagged_snippet,
            severity=e.severity, detection_stage=e.detection_stage, confidence=e.confidence,
            timestamp=e.timestamp, reviewed=e.reviewed, false_positive=e.false_positive,
        )
        for e, tool in events_result.all()
    ]

    coverage_result = await db.execute(select(BrowserCoverage).where(BrowserCoverage.endpoint_id == endpoint.id))
    coverage = [
        BrowserCoverageIn(
            browser_name=c.browser_name, coverage_state=c.coverage_state, private_mode_gap=c.private_mode_gap,
            extension_version=c.extension_version, last_seen=c.last_seen,
        )
        for c in coverage_result.scalars().all()
    ]

    return EndpointProfileDetail(
        id=endpoint.id, pc_name=endpoint.pc_name, os=endpoint.os, department_id=endpoint.department_id,
        logged_in_user=endpoint.logged_in_user, agent_version=endpoint.agent_version,
        last_heartbeat=endpoint.last_heartbeat, discovered_tools=tools, pii_events=events,
        llm_status=endpoint.llm_status, llm_error=endpoint.llm_error, llm_checked_at=endpoint.llm_checked_at,
        stage2_failures_total=endpoint.stage2_failures_total or 0,
        coverage_issues=sum(1 for c in coverage if c.coverage_state != "active"),
        browser_coverage=coverage, effective_config=await effective_config(db, endpoint),
        enrollment_reset=endpoint.agent_token_hash is None,
    )


@router.post("/endpoints/{endpoint_id}/reset-enrollment", response_model=EndpointProfile)
async def reset_endpoint_enrollment(
    endpoint_id: str,
    ctx: AuthContext = Depends(require_can_configure),
    db: AsyncSession = Depends(get_db),
):
    # Revokes the endpoint's current agent token and lets the next
    # /agent/register for this PC name claim the record (reinstall, rebuilt
    # PC, or a database restored from backup). Registration refuses an
    # already-enrolled PC name otherwise, so this is the only way to re-bind.
    result = await db.execute(select(Endpoint).where(Endpoint.id == endpoint_id))
    endpoint = result.scalar_one_or_none()
    if endpoint is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Endpoint not found")
    check_department_scope(ctx, endpoint.department_id)

    was_enrolled = endpoint.agent_token_hash is not None
    endpoint.agent_token_hash = None
    db.add(
        ConfigAuditLog(
            changed_by=ctx.admin_id,
            scope_type="endpoint",
            scope_id=str(endpoint.id),
            field_changed="enrollment",
            old_value="enrolled" if was_enrolled else "reset",
            new_value="reset",
        )
    )
    await db.commit()
    await db.refresh(endpoint)
    return endpoint


@router.patch("/endpoints/{endpoint_id}/department", response_model=EndpointProfile)
async def assign_endpoint_department(
    endpoint_id: str,
    payload: EndpointDepartmentUpdate,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    # Not in the TRD's endpoint list, but required for the RBAC model to
    # function at all without AD/HRIS sync wired to a real directory
    # (Implementation Plan Phase 8, currently blocked on credentials) —
    # an unambiguous gap, resolved without contradicting any finalized doc.
    check_department_scope(ctx, payload.department_id)
    result = await db.execute(select(Endpoint).where(Endpoint.id == endpoint_id))
    endpoint = result.scalar_one_or_none()
    if endpoint is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Endpoint not found")
    if ctx.role != "super_admin":
        check_department_scope(ctx, endpoint.department_id)

    endpoint.department_id = payload.department_id
    await db.commit()
    await db.refresh(endpoint)
    return endpoint


@router.get("/discovery/stats", response_model=list[DiscoveryStatsEntry])
async def discovery_stats(
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    scope = resolve_department_scope(ctx, department_id)

    stmt = (
        select(
            AIProductCatalog.id,
            AIProductCatalog.product_name_guess,
            AIProductCatalog.category,
            func.count(func.distinct(EndpointInventory.endpoint_id)).label("endpoint_count"),
        )
        .join(EndpointInventory, EndpointInventory.catalog_id == AIProductCatalog.id)
        .where(AIProductCatalog.is_ai_product.is_(True))
    )
    if scope:
        stmt = stmt.join(Endpoint, Endpoint.id == EndpointInventory.endpoint_id).where(Endpoint.department_id == scope)
    stmt = stmt.group_by(AIProductCatalog.id).order_by(func.count(func.distinct(EndpointInventory.endpoint_id)).desc())

    result = await db.execute(stmt)
    return [
        DiscoveryStatsEntry(
            catalog_id=row.id, product_name_guess=row.product_name_guess,
            category=row.category, endpoint_count=row.endpoint_count,
        )
        for row in result.all()
    ]


@router.get("/discovery/tool/{catalog_id}/endpoints", response_model=list[EndpointProfile])
async def endpoints_using_tool(
    catalog_id: str,
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    stmt = (
        select(Endpoint)
        .join(EndpointInventory, EndpointInventory.endpoint_id == Endpoint.id)
        .where(EndpointInventory.catalog_id == catalog_id)
        .order_by(Endpoint.pc_name)
    )
    stmt = _scope_stmt(stmt, ctx, department_id, Endpoint.department_id)
    result = await db.execute(stmt)
    return result.scalars().all()


@router.get("/pii-board/trends")
async def pii_trends(
    days: int = 14,
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    scope = resolve_department_scope(ctx, department_id)

    today = datetime.now(timezone.utc).date()
    day_list = [today - timedelta(days=offset) for offset in range(days - 1, -1, -1)]
    window_start = datetime(day_list[0].year, day_list[0].month, day_list[0].day, tzinfo=timezone.utc)

    stmt = select(PiiEvent.timestamp, PiiEvent.severity, PiiEvent.category).where(PiiEvent.timestamp >= window_start)
    if scope:
        stmt = stmt.where(PiiEvent.department_id == scope)
    result = await db.execute(stmt)

    day_index = {d.isoformat(): i for i, d in enumerate(day_list)}
    severities = ["critical", "high", "medium"]
    categories = ["personnel_name", "project_name", "department", "structured_id", "semantic"]
    by_severity = {s: [0] * days for s in severities}
    by_category = {c: [0] * days for c in categories}

    for ts, severity, category in result.all():
        idx = day_index.get(ts.date().isoformat())
        if idx is None:
            continue
        by_severity[severity][idx] += 1
        by_category[category][idx] += 1

    return {"days": [d.isoformat() for d in day_list], "by_severity": by_severity, "by_category": by_category}


@router.get("/insights")
async def list_insights(
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    from db_models import InsightBulletin

    scope = resolve_department_scope(ctx, department_id)
    stmt = select(InsightBulletin).order_by(InsightBulletin.generated_at.desc()).limit(50)
    if scope:
        # Org-wide bulletins aggregate every department's findings, so a
        # department-scoped view shows only that department's bulletins.
        stmt = stmt.where(InsightBulletin.department_id == scope)
    result = await db.execute(stmt)
    return [
        {
            "id": str(b.id), "department_id": str(b.department_id) if b.department_id else None,
            "generated_at": b.generated_at.isoformat(), "summary_text": b.summary_text,
        }
        for b in result.scalars().all()
    ]
