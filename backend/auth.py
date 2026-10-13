import hashlib
import secrets
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone

import bcrypt
from fastapi import Depends, HTTPException, status
from fastapi.security import HTTPAuthorizationCredentials, HTTPBearer
from jose import JWTError, jwt
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from config import settings
from db import get_db
from db_models import AdminUser, Endpoint

bearer_scheme = HTTPBearer(auto_error=False)


def hash_password(password: str) -> str:
    return bcrypt.hashpw(password.encode("utf-8"), bcrypt.gensalt()).decode("utf-8")


def verify_password(password: str, password_hash: str) -> bool:
    return bcrypt.checkpw(password.encode("utf-8"), password_hash.encode("utf-8"))


@dataclass
class AuthContext:
    admin_id: str
    username: str
    role: str  # 'super_admin' | 'admin'
    department_id: str | None
    must_change_password: bool = False


def create_access_token(
    admin_id: str, username: str, role: str, department_id: str | None, must_change_password: bool = False
) -> str:
    expire = datetime.now(timezone.utc) + timedelta(minutes=settings.jwt_expire_minutes)
    payload = {
        "sub": username,
        "admin_id": admin_id,
        "role": role,
        "department_id": department_id,
        "must_change_password": must_change_password,
        "exp": expire,
    }
    return jwt.encode(payload, settings.jwt_secret, algorithm=settings.jwt_algorithm)


def decode_access_token(token: str) -> AuthContext:
    try:
        payload = jwt.decode(token, settings.jwt_secret, algorithms=[settings.jwt_algorithm])
    except JWTError as exc:
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Invalid or expired token") from exc
    return AuthContext(
        admin_id=payload["admin_id"],
        username=payload["sub"],
        role=payload["role"],
        department_id=payload.get("department_id"),
        must_change_password=bool(payload.get("must_change_password", False)),
    )


async def require_admin_pending_password_change(
    credentials: HTTPAuthorizationCredentials = Depends(bearer_scheme),
) -> AuthContext:
    """Accepts any valid admin token, including one issued before the forced
    first-login password change. Only /auth/change-password uses this."""
    if credentials is None:
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Missing credentials")
    return decode_access_token(credentials.credentials)


async def require_admin(
    ctx: AuthContext = Depends(require_admin_pending_password_change),
) -> AuthContext:
    # The forced password change must hold at the API, not just in the
    # dashboard's routing: a token issued while the password is still the
    # initial one can do nothing except change it.
    if ctx.must_change_password:
        raise HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Password change required")
    return ctx


async def require_super_admin(
    ctx: AuthContext = Depends(require_admin),
) -> AuthContext:
    # Super Admin actions are restricted to a distinct set of endpoints that
    # check role explicitly — an Admin account can never reach these
    # regardless of client-side manipulation (Backend Schema §3).
    if ctx.role != "super_admin":
        raise HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Super Admin privileges required")
    return ctx


async def require_can_configure(
    ctx: AuthContext = Depends(require_admin),
    db: AsyncSession = Depends(get_db),
) -> AuthContext:
    # Re-checked fresh from the DB on every call (not trusted from the JWT):
    # a Super Admin can revoke can_configure at any time and it must take
    # effect immediately, not only after the Admin's token expires.
    if ctx.role == "super_admin":
        return ctx
    result = await db.execute(select(AdminUser.can_configure).where(AdminUser.id == ctx.admin_id))
    can_configure = result.scalar_one_or_none()
    if not can_configure:
        raise HTTPException(
            status_code=status.HTTP_403_FORBIDDEN,
            detail="Your configuration permission has been disabled by the Super Admin.",
        )
    return ctx


def check_department_scope(ctx: AuthContext, target_department_id) -> None:
    """Raise 403 if a non-super-admin caller requests a department other
    than their own — the server-side check that makes the dashboard's
    department filtering an actual security boundary, not just a UI
    convenience (Backend Schema §3, Implementation Plan Phase 6 gate)."""
    if ctx.role == "super_admin":
        return
    if target_department_id is None or str(ctx.department_id) != str(target_department_id):
        raise HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Not authorized for this department")


def resolve_department_scope(ctx: AuthContext, requested_department_id: str | None) -> str | None:
    """Resolves the department_id an optional-filter list endpoint should
    apply, given what the caller asked for.

    - Super Admin + no filter -> None (no filter — sees every department).
    - Super Admin + a filter -> that department.
    - Admin + no filter -> the Admin's own department (their default scope).
    - Admin + a filter that isn't their own department -> 403.

    This must NOT silently substitute the Admin's own department when they
    explicitly asked for a different one — that would return 200 with the
    wrong (but technically "safe", since it's their own) data instead of
    failing loudly, which defeats the negative tests the Implementation
    Plan's Phase 6 security gate requires ("must fail when attempting any
    other department's data, verified via direct API calls").
    """
    if ctx.role == "super_admin":
        return requested_department_id
    if requested_department_id is not None and str(requested_department_id) != str(ctx.department_id):
        raise HTTPException(status_code=status.HTTP_403_FORBIDDEN, detail="Not authorized for this department")
    return ctx.department_id


def generate_agent_token() -> str:
    return secrets.token_urlsafe(32)


def hash_token(token: str) -> str:
    return hashlib.sha256(token.encode("utf-8")).hexdigest()


async def require_agent(
    credentials: HTTPAuthorizationCredentials = Depends(bearer_scheme),
    db: AsyncSession = Depends(get_db),
) -> Endpoint:
    if credentials is None:
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Missing credentials")
    token_hash = hash_token(credentials.credentials)
    result = await db.execute(select(Endpoint).where(Endpoint.agent_token_hash == token_hash))
    endpoint = result.scalar_one_or_none()
    if endpoint is None:
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Invalid agent token")
    return endpoint
