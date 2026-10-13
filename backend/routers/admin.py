from datetime import datetime, timezone

from fastapi import APIRouter, Depends, HTTPException, status
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from auth import (
    AuthContext,
    create_access_token,
    hash_password,
    require_admin_pending_password_change,
    verify_password,
)
from db import get_db
from db_models import AdminUser
from models import AdminLoginRequest, AdminLoginResponse, ChangePasswordRequest

router = APIRouter(tags=["admin"])


@router.post("/auth/login", response_model=AdminLoginResponse)
async def login(payload: AdminLoginRequest, db: AsyncSession = Depends(get_db)):
    result = await db.execute(select(AdminUser).where(AdminUser.username == payload.username))
    user = result.scalar_one_or_none()
    if user is None or not verify_password(payload.password, user.password_hash):
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Invalid username or password")

    user.last_login = datetime.now(timezone.utc)
    await db.commit()

    department_id = str(user.department_id) if user.department_id else None
    return AdminLoginResponse(
        access_token=create_access_token(
            str(user.id), user.username, user.role, department_id, user.must_change_password
        ),
        role=user.role,
        department_id=user.department_id,
        must_change_password=user.must_change_password,
    )


@router.post("/auth/change-password")
async def change_password(
    payload: ChangePasswordRequest,
    ctx: AuthContext = Depends(require_admin_pending_password_change),
    db: AsyncSession = Depends(get_db),
):
    result = await db.execute(select(AdminUser).where(AdminUser.id == ctx.admin_id))
    user = result.scalar_one()
    if not verify_password(payload.current_password, user.password_hash):
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Current password is incorrect")

    user.password_hash = hash_password(payload.new_password)
    user.must_change_password = False
    await db.commit()
    # The caller's current token still carries the pending-change flag, so
    # hand back a fresh one that unlocks the rest of the API.
    department_id = str(user.department_id) if user.department_id else None
    return {
        "status": "ok",
        "access_token": create_access_token(str(user.id), user.username, user.role, department_id),
    }
