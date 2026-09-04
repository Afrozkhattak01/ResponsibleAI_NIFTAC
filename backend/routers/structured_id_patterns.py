from fastapi import APIRouter, Depends, HTTPException, status
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from auth import AuthContext, check_department_scope, require_admin, require_can_configure, resolve_department_scope
from db import get_db
from db_models import StructuredIdPattern
from models import StructuredIdPatternIn, StructuredIdPatternOut

router = APIRouter(tags=["structured-id-patterns"])


@router.get("/structured-id-patterns", response_model=list[StructuredIdPatternOut])
async def list_structured_id_patterns(
    department_id: str | None = None,
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    scope = resolve_department_scope(ctx, department_id)
    stmt = select(StructuredIdPattern).order_by(StructuredIdPattern.label)
    if scope:
        stmt = stmt.where(
            (StructuredIdPattern.department_id == scope) | (StructuredIdPattern.department_id.is_(None))
        )
    result = await db.execute(stmt)
    return result.scalars().all()


@router.post("/structured-id-patterns", response_model=StructuredIdPatternOut)
async def add_structured_id_pattern(
    payload: StructuredIdPatternIn,
    ctx: AuthContext = Depends(require_can_configure),
    db: AsyncSession = Depends(get_db),
):
    check_department_scope(ctx, payload.department_id)
    entry = StructuredIdPattern(label=payload.label, pattern=payload.pattern, department_id=payload.department_id)
    db.add(entry)
    await db.commit()
    await db.refresh(entry)
    return entry


@router.delete("/structured-id-patterns/{pattern_id}", status_code=status.HTTP_204_NO_CONTENT)
async def delete_structured_id_pattern(
    pattern_id: str,
    ctx: AuthContext = Depends(require_can_configure),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(select(StructuredIdPattern).where(StructuredIdPattern.id == pattern_id))
    entry = result.scalar_one_or_none()
    if entry is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Pattern not found")
    check_department_scope(ctx, entry.department_id)

    await db.delete(entry)
    await db.commit()
