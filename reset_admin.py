import asyncio
from sqlalchemy import delete
from auth import hash_password
from db import async_session
from db_models import AdminUser

async def main():
    async with async_session() as s:
        await s.execute(delete(AdminUser).where(AdminUser.username == "admin"))
        s.add(AdminUser(
            username="admin",
            password_hash=hash_password("admin123"),
            role="super_admin",
            department_id=None,
        ))
        await s.commit()
        print("admin reset to admin123")

asyncio.run(main())
