from fastapi import APIRouter, Depends, HTTPException, status
from sqlalchemy import select
from sqlalchemy.exc import IntegrityError
from sqlalchemy.ext.asyncio import AsyncSession

from auth import AuthContext, hash_password, require_super_admin
from db import get_db
from db_models import AdminUser
from models import AdminPermissionUpdateRequest, AdminUserCreateRequest, AdminUserOut

router = APIRouter(tags=["admins"])


@router.get("/admins", response_model=list[AdminUserOut])
async def list_admins(
    _ctx: AuthContext = Depends(require_super_admin),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(select(AdminUser).order_by(AdminUser.username))
    return result.scalars().all()


@router.post("/admins", response_model=AdminUserOut)
async def create_admin(
    payload: AdminUserCreateRequest,
    ctx: AuthContext = Depends(require_super_admin),
    db: AsyncSession = Depends(get_db),
):
    # Created only by Super Admin, always department-scoped (PRD §4) — a
    # standing admin_users CHECK constraint additionally enforces
    # role='admin' can never have a NULL department_id at the DB layer.
    admin = AdminUser(
        username=payload.username,
        password_hash=hash_password(payload.password),
        role="admin",
        department_id=payload.department_id,
        can_configure=payload.can_configure,
        created_by=ctx.admin_id,
    )
    db.add(admin)
    try:
        await db.commit()
    except IntegrityError as exc:
        await db.rollback()
        raise HTTPException(status_code=status.HTTP_409_CONFLICT, detail="Username already exists") from exc
    await db.refresh(admin)
    return admin


@router.patch("/admins/{admin_id}/permissions", response_model=AdminUserOut)
async def update_admin_permissions(
    admin_id: str,
    payload: AdminPermissionUpdateRequest,
    _ctx: AuthContext = Depends(require_super_admin),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(select(AdminUser).where(AdminUser.id == admin_id))
    admin = result.scalar_one_or_none()
    if admin is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Admin not found")
    if admin.role == "super_admin":
        raise HTTPException(status_code=status.HTTP_400_BAD_REQUEST, detail="Cannot modify a Super Admin account")

    if payload.can_configure is not None:
        admin.can_configure = payload.can_configure
    if payload.department_id is not None:
        admin.department_id = payload.department_id

    await db.commit()
    await db.refresh(admin)
    return admin
