import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import pytest
from httpx import ASGITransport, AsyncClient
from sqlalchemy import text

from auth import create_access_token, hash_password
from db import async_session, engine
from db_models import AdminUser, Department
from main import app

TABLES = [
    "pii_events",
    "endpoint_inventory",
    "browser_coverage",
    "ai_product_catalog",
    "config_audit_log",
    "monitoring_config",
    "gazetteer_personnel",
    "gazetteer_projects",
    "insight_bulletins",
    "endpoints",
    "admin_users",
    "departments",
]


@pytest.fixture(autouse=True)
async def clean_db():
    async with engine.begin() as conn:
        await conn.execute(text(f"TRUNCATE {', '.join(TABLES)} RESTART IDENTITY CASCADE"))
    yield


@pytest.fixture
async def db_session():
    async with async_session() as session:
        yield session
        await session.rollback()


@pytest.fixture
async def client():
    transport = ASGITransport(app=app)
    async with AsyncClient(transport=transport, base_url="http://test") as ac:
        yield ac


@pytest.fixture
async def department(db_session):
    dept = Department(name="Engineering", description="Builds and maintains the core product")
    db_session.add(dept)
    await db_session.commit()
    await db_session.refresh(dept)
    return dept


@pytest.fixture
async def admin_user(db_session):
    """A Super Admin — org-wide scope, no department."""
    user = AdminUser(
        username="admin",
        password_hash=hash_password("correct-horse-battery-staple"),
        role="super_admin",
        department_id=None,
    )
    db_session.add(user)
    await db_session.commit()
    await db_session.refresh(user)
    return user


@pytest.fixture
def admin_token(admin_user):
    return create_access_token(str(admin_user.id), admin_user.username, admin_user.role, None)


@pytest.fixture
def admin_headers(admin_token):
    return {"Authorization": f"Bearer {admin_token}"}


@pytest.fixture
async def department_admin_user(db_session, department):
    """A department-scoped Admin, for RBAC negative/positive tests."""
    user = AdminUser(
        username="dept-admin",
        password_hash=hash_password("correct-horse-battery-staple"),
        role="admin",
        department_id=department.id,
        can_configure=True,
    )
    db_session.add(user)
    await db_session.commit()
    await db_session.refresh(user)
    return user


@pytest.fixture
def department_admin_token(department_admin_user):
    return create_access_token(
        str(department_admin_user.id),
        department_admin_user.username,
        department_admin_user.role,
        str(department_admin_user.department_id),
    )


@pytest.fixture
def department_admin_headers(department_admin_token):
    return {"Authorization": f"Bearer {department_admin_token}"}
