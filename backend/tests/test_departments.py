async def test_list_departments_requires_auth(client):
    resp = await client.get("/api/v1/departments")
    assert resp.status_code == 401


async def test_department_admin_can_list_departments(client, department_admin_headers, department):
    resp = await client.get("/api/v1/departments", headers=department_admin_headers)
    assert resp.status_code == 200
    assert any(d["id"] == str(department.id) for d in resp.json())


async def test_super_admin_creates_department(client, admin_headers):
    resp = await client.post(
        "/api/v1/departments", json={"name": "Finance", "description": "Handles money"}, headers=admin_headers
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["name"] == "Finance"
    assert body["description"] == "Handles money"


async def test_admin_cannot_create_department(client, department_admin_headers):
    resp = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=department_admin_headers)
    assert resp.status_code == 403


async def test_super_admin_updates_department(client, admin_headers, department):
    resp = await client.patch(
        f"/api/v1/departments/{department.id}",
        json={"name": "Engineering", "description": "Updated description"},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    assert resp.json()["description"] == "Updated description"


async def test_admin_cannot_update_department(client, department_admin_headers, department):
    resp = await client.patch(
        f"/api/v1/departments/{department.id}", json={"name": "X"}, headers=department_admin_headers
    )
    assert resp.status_code == 403
