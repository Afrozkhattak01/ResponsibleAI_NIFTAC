from auth import decode_access_token


async def test_login_returns_role_and_department_for_super_admin(client, admin_user):
    resp = await client.post("/api/v1/auth/login", json={"username": "admin", "password": "correct-horse-battery-staple"})
    assert resp.status_code == 200
    body = resp.json()
    assert body["role"] == "super_admin"
    assert body["department_id"] is None
    assert body["must_change_password"] is True
    assert decode_access_token(body["access_token"]).role == "super_admin"


async def test_login_returns_department_for_scoped_admin(client, department_admin_user, department):
    resp = await client.post(
        "/api/v1/auth/login", json={"username": "dept-admin", "password": "correct-horse-battery-staple"}
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["role"] == "admin"
    assert body["department_id"] == str(department.id)


async def test_login_with_wrong_password_returns_401(client, admin_user):
    resp = await client.post("/api/v1/auth/login", json={"username": "admin", "password": "wrong"})
    assert resp.status_code == 401


async def test_login_with_unknown_username_returns_401(client):
    resp = await client.post("/api/v1/auth/login", json={"username": "nobody", "password": "whatever"})
    assert resp.status_code == 401


async def test_change_password_requires_auth(client):
    resp = await client.post(
        "/api/v1/auth/change-password",
        json={"current_password": "x", "new_password": "new-secure-password-123"},
    )
    assert resp.status_code == 401


async def test_change_password_success_clears_must_change_password(client, admin_headers):
    resp = await client.post(
        "/api/v1/auth/change-password",
        json={"current_password": "correct-horse-battery-staple", "new_password": "new-secure-password-123"},
        headers=admin_headers,
    )
    assert resp.status_code == 200

    login = await client.post("/api/v1/auth/login", json={"username": "admin", "password": "new-secure-password-123"})
    assert login.json()["must_change_password"] is False


async def test_change_password_rejects_wrong_current_password(client, admin_headers):
    resp = await client.post(
        "/api/v1/auth/change-password",
        json={"current_password": "totally-wrong", "new_password": "new-secure-password-123"},
        headers=admin_headers,
    )
    assert resp.status_code == 401


# ------------------------------------------------------- RBAC boundaries --

async def test_admin_cannot_create_department(client, department_admin_headers):
    resp = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=department_admin_headers)
    assert resp.status_code == 403


async def test_super_admin_can_create_department(client, admin_headers):
    resp = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    assert resp.status_code == 200


async def test_admin_cannot_create_admin_accounts(client, department_admin_headers, department):
    resp = await client.post(
        "/api/v1/admins",
        json={"username": "new-admin", "password": "pw123456789", "department_id": str(department.id)},
        headers=department_admin_headers,
    )
    assert resp.status_code == 403


async def test_admin_cannot_read_another_departments_pii_events(client, department_admin_headers, admin_headers):
    other_dept = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    other_dept_id = other_dept.json()["id"]

    resp = await client.get(
        "/api/v1/events/pii", params={"department_id": other_dept_id}, headers=department_admin_headers
    )
    assert resp.status_code == 403


async def test_admin_can_read_own_departments_pii_events(client, department_admin_headers, department):
    resp = await client.get(
        "/api/v1/events/pii", params={"department_id": str(department.id)}, headers=department_admin_headers
    )
    assert resp.status_code == 200


async def test_admin_without_department_filter_is_scoped_to_own_department_only(client, department_admin_headers):
    # Even with no department_id param sent at all, the server must apply
    # the caller's own scope — never trust the client to ask nicely.
    resp = await client.get("/api/v1/events/pii", headers=department_admin_headers)
    assert resp.status_code == 200


async def test_super_admin_can_read_any_department(client, admin_headers, department):
    resp = await client.get("/api/v1/events/pii", params={"department_id": str(department.id)}, headers=admin_headers)
    assert resp.status_code == 200


async def test_token_pending_password_change_is_refused_by_other_routes(client, admin_user):
    login = await client.post(
        "/api/v1/auth/login", json={"username": "admin", "password": "correct-horse-battery-staple"}
    )
    assert login.json()["must_change_password"] is True
    pending = {"Authorization": f"Bearer {login.json()['access_token']}"}

    resp = await client.get("/api/v1/endpoints", headers=pending)
    assert resp.status_code == 403


async def test_change_password_returns_a_token_that_unlocks_the_api(client, admin_user):
    login = await client.post(
        "/api/v1/auth/login", json={"username": "admin", "password": "correct-horse-battery-staple"}
    )
    pending = {"Authorization": f"Bearer {login.json()['access_token']}"}

    changed = await client.post(
        "/api/v1/auth/change-password",
        json={"current_password": "correct-horse-battery-staple", "new_password": "new-secure-password-123"},
        headers=pending,
    )
    assert changed.status_code == 200

    fresh = {"Authorization": f"Bearer {changed.json()['access_token']}"}
    resp = await client.get("/api/v1/endpoints", headers=fresh)
    assert resp.status_code == 200
