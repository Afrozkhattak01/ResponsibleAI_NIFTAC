from fastapi import APIRouter, Depends, HTTPException, status
from sqlalchemy import and_, or_, select
from sqlalchemy.dialects.postgresql import insert
from sqlalchemy.ext.asyncio import AsyncSession

from auth import AuthContext, check_department_scope, require_admin, require_can_configure
from db import get_db
from db_models import ConfigAuditLog, Endpoint, MonitoringConfig
from models import ConfigAuditLogOut, MonitoringConfigOut, MonitoringConfigUpdate

router = APIRouter(tags=["config"])

_FIELDS = ["web_extension_enabled", "desktop_discovery_enabled", "desktop_pii_monitoring_enabled"]


async def _check_scope(ctx: AuthContext, db: AsyncSession, scope_type: str, scope_id: str) -> None:
    """Department admins may only read or write config for their own
    department, or for a person whose every endpoint is in it. A person is
    identified by the logged_in_user their endpoints report."""
    if scope_type == "department":
        check_department_scope(ctx, scope_id)
        return
    if ctx.role == "super_admin":
        return
    departments = (
        (await db.execute(select(Endpoint.department_id).where(Endpoint.logged_in_user == scope_id))).scalars().all()
    )
    if not departments or any(str(d) != str(ctx.department_id) for d in departments):
        raise HTTPException(
            status_code=status.HTTP_403_FORBIDDEN,
            detail="Not authorized for this person: they have no endpoint in your department",
        )


@router.get("/config", response_model=MonitoringConfigOut | None)
async def get_config(
    scope_type: str,
    scope_id: str,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    await _check_scope(ctx, db, scope_type, scope_id)
    result = await db.execute(
        select(MonitoringConfig).where(MonitoringConfig.scope_type == scope_type, MonitoringConfig.scope_id == scope_id)
    )
    return result.scalar_one_or_none()


@router.patch("/config", response_model=MonitoringConfigOut)
async def update_config(
    payload: MonitoringConfigUpdate,
    ctx: AuthContext = Depends(require_can_configure),
    db: AsyncSession = Depends(get_db),
):
    await _check_scope(ctx, db, payload.scope_type, payload.scope_id)

    existing_result = await db.execute(
        select(MonitoringConfig).where(
            MonitoringConfig.scope_type == payload.scope_type, MonitoringConfig.scope_id == payload.scope_id
        )
    )
    existing = existing_result.scalar_one_or_none()
    old_values = {f: getattr(existing, f) if existing else None for f in _FIELDS}

    stmt = (
        insert(MonitoringConfig)
        .values(
            scope_type=payload.scope_type,
            scope_id=payload.scope_id,
            web_extension_enabled=payload.web_extension_enabled,
            desktop_discovery_enabled=payload.desktop_discovery_enabled,
            desktop_pii_monitoring_enabled=payload.desktop_pii_monitoring_enabled,
            set_by=ctx.admin_id,
        )
        .on_conflict_do_update(
            index_elements=[MonitoringConfig.scope_type, MonitoringConfig.scope_id],
            set_={
                "web_extension_enabled": payload.web_extension_enabled,
                "desktop_discovery_enabled": payload.desktop_discovery_enabled,
                "desktop_pii_monitoring_enabled": payload.desktop_pii_monitoring_enabled,
                "set_by": ctx.admin_id,
            },
        )
        .returning(MonitoringConfig)
    )
    result = await db.execute(stmt)
    updated = result.scalar_one()

    new_values = {
        "web_extension_enabled": payload.web_extension_enabled,
        "desktop_discovery_enabled": payload.desktop_discovery_enabled,
        "desktop_pii_monitoring_enabled": payload.desktop_pii_monitoring_enabled,
    }
    for field in _FIELDS:
        if old_values[field] != new_values[field]:
            db.add(
                ConfigAuditLog(
                    changed_by=ctx.admin_id,
                    scope_type=payload.scope_type,
                    scope_id=payload.scope_id,
                    field_changed=field,
                    old_value=str(old_values[field]),
                    new_value=str(new_values[field]),
                )
            )

    await db.commit()
    await db.refresh(updated)
    return updated


@router.get("/config/audit-log", response_model=list[ConfigAuditLogOut])
async def get_config_audit_log(
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    # Append-only at the application layer: no PATCH/DELETE route exists
    # for this table anywhere in the API (Security Gate Checklist "audit
    # log integrity").
    stmt = select(ConfigAuditLog).order_by(ConfigAuditLog.changed_at.desc()).limit(500)
    if ctx.role != "super_admin":
        # A department admin sees changes to their department, to people
        # using its endpoints, and to its endpoints themselves.
        rows = (
            await db.execute(
                select(Endpoint.id, Endpoint.logged_in_user).where(Endpoint.department_id == ctx.department_id)
            )
        ).all()
        endpoint_ids = [str(r.id) for r in rows]
        users = [r.logged_in_user for r in rows if r.logged_in_user]
        stmt = stmt.where(
            or_(
                and_(ConfigAuditLog.scope_type == "department", ConfigAuditLog.scope_id == str(ctx.department_id)),
                and_(ConfigAuditLog.scope_type == "user", ConfigAuditLog.scope_id.in_(users)),
                and_(ConfigAuditLog.scope_type == "endpoint", ConfigAuditLog.scope_id.in_(endpoint_ids)),
            )
        )
    result = await db.execute(stmt)
    return result.scalars().all()
