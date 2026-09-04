async def test_list_admins_requires_super_admin(client, department_admin_headers):
    resp = await client.get("/api/v1/admins", headers=department_admin_headers)
    assert resp.status_code == 403


async def test_super_admin_creates_department_scoped_admin(client, admin_headers, department):
    resp = await client.post(
        "/api/v1/admins",
        json={"username": "new-admin", "password": "a-secure-password-123", "department_id": str(department.id)},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["role"] == "admin"
    assert body["department_id"] == str(department.id)
    assert body["can_configure"] is True


async def test_created_admin_can_immediately_log_in(client, admin_headers, department):
    await client.post(
        "/api/v1/admins",
        json={"username": "new-admin", "password": "a-secure-password-123", "department_id": str(department.id)},
        headers=admin_headers,
    )
    login = await client.post("/api/v1/auth/login", json={"username": "new-admin", "password": "a-secure-password-123"})
    assert login.status_code == 200
    assert login.json()["role"] == "admin"


async def test_duplicate_admin_username_returns_409(client, admin_headers, department):
    payload = {"username": "dupe", "password": "a-secure-password-123", "department_id": str(department.id)}
    first = await client.post("/api/v1/admins", json=payload, headers=admin_headers)
    second = await client.post("/api/v1/admins", json=payload, headers=admin_headers)
    assert first.status_code == 200
    assert second.status_code == 409


async def test_super_admin_can_revoke_can_configure(client, admin_headers, department_admin_user):
    resp = await client.patch(
        f"/api/v1/admins/{department_admin_user.id}/permissions",
        json={"can_configure": False},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    assert resp.json()["can_configure"] is False


async def test_revoked_can_configure_blocks_config_write_immediately(
    client, admin_headers, department_admin_headers, department_admin_user, department
):
    # Even though the Admin's JWT was issued before the revocation, the
    # very next config-write call must be rejected — can_configure is
    # re-checked fresh from the DB, not trusted from the token.
    write = {
        "scope_type": "department",
        "scope_id": str(department.id),
        "web_extension_enabled": False,
        "desktop_discovery_enabled": True,
        "desktop_pii_monitoring_enabled": True,
    }
    first = await client.patch("/api/v1/config", json=write, headers=department_admin_headers)
    assert first.status_code == 200

    await client.patch(
        f"/api/v1/admins/{department_admin_user.id}/permissions",
        json={"can_configure": False},
        headers=admin_headers,
    )

    second = await client.patch("/api/v1/config", json=write, headers=department_admin_headers)
    assert second.status_code == 403


async def test_admin_cannot_modify_own_permissions(client, department_admin_headers, department_admin_user):
    resp = await client.patch(
        f"/api/v1/admins/{department_admin_user.id}/permissions",
        json={"can_configure": True},
        headers=department_admin_headers,
    )
    assert resp.status_code == 403
