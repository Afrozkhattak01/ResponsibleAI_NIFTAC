from fastapi import APIRouter, Depends, HTTPException, status
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from auth import AuthContext, require_admin, require_super_admin
from db import get_db
from db_models import Department
from models import DepartmentIn, DepartmentOut, DepartmentUpdate

router = APIRouter(tags=["departments"])


@router.get("/departments", response_model=list[DepartmentOut])
async def list_departments(
    _ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(select(Department).order_by(Department.name))
    return result.scalars().all()


@router.post("/departments", response_model=DepartmentOut)
async def create_department(
    payload: DepartmentIn,
    _ctx: AuthContext = Depends(require_super_admin),
    db: AsyncSession = Depends(get_db),
):
    dept = Department(name=payload.name, description=payload.description)
    db.add(dept)
    await db.commit()
    await db.refresh(dept)
    return dept


@router.patch("/departments/{department_id}", response_model=DepartmentOut)
async def update_department(
    department_id: str,
    payload: DepartmentUpdate,
    _ctx: AuthContext = Depends(require_super_admin),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(select(Department).where(Department.id == department_id))
    dept = result.scalar_one_or_none()
    if dept is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Department not found")
    changes = payload.model_dump(exclude_unset=True)
    if changes.get("name"):
        dept.name = changes["name"]
    if "description" in changes:
        dept.description = changes["description"]
    if "alert_webhook_url" in changes:
        dept.alert_webhook_url = changes["alert_webhook_url"] or None
    await db.commit()
    await db.refresh(dept)
    return dept
