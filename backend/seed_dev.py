import asyncio

from sqlalchemy import select

from auth import hash_password
from db import async_session
from db_models import AdminUser


async def main():
    async with async_session() as session:
        result = await session.execute(select(AdminUser).where(AdminUser.username == "admin"))
        if result.scalar_one_or_none() is None:
            session.add(
                AdminUser(
                    username="admin",
                    password_hash=hash_password("admin123"),
                    role="super_admin",
                    department_id=None,
                )
            )
            await session.commit()
            print("Created Super Admin: admin / admin123 (must be changed on first login)")
        else:
            print("Admin user already exists")


if __name__ == "__main__":
    asyncio.run(main())
