from fastapi import APIRouter, Depends
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from auth import AuthContext, check_department_scope, require_admin, resolve_department_scope
from db import get_db
from db_models import GazetteerPersonnel, GazetteerProject
from models import GazetteerPersonnelIn, GazetteerPersonnelOut, GazetteerProjectIn, GazetteerProjectOut

router = APIRouter(tags=["gazetteer"])


@router.get("/gazetteer/personnel", response_model=list[GazetteerPersonnelOut])
async def list_personnel(
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    scope = resolve_department_scope(ctx, department_id)
    stmt = select(GazetteerPersonnel).order_by(GazetteerPersonnel.full_name)
    if scope:
        stmt = stmt.where(GazetteerPersonnel.department_id == scope)
    result = await db.execute(stmt)
    return result.scalars().all()


@router.post("/gazetteer/personnel", response_model=GazetteerPersonnelOut)
async def add_personnel(
    payload: GazetteerPersonnelIn,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    # Manual CSV/UI fallback path (PRD §6.3) for personnel not present in
    # the primary AD/HRIS directory (e.g. contractors) — real sync is a
    # separate scheduled job (Implementation Plan Phase 8).
    check_department_scope(ctx, payload.department_id)
    entry = GazetteerPersonnel(full_name=payload.full_name, department_id=payload.department_id, source="manual")
    db.add(entry)
    await db.commit()
    await db.refresh(entry)
    return entry


@router.get("/gazetteer/projects", response_model=list[GazetteerProjectOut])
async def list_projects(
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    scope = resolve_department_scope(ctx, department_id)
    stmt = select(GazetteerProject).order_by(GazetteerProject.project_name)
    if scope:
        stmt = stmt.where(GazetteerProject.department_id == scope)
    result = await db.execute(stmt)
    return result.scalars().all()


@router.post("/gazetteer/projects", response_model=GazetteerProjectOut)
async def add_project(
    payload: GazetteerProjectIn,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    check_department_scope(ctx, payload.department_id)
    entry = GazetteerProject(
        project_name=payload.project_name,
        codenames=payload.codenames,
        department_id=payload.department_id,
        source="manual",
    )
    db.add(entry)
    await db.commit()
    await db.refresh(entry)
    return entry
