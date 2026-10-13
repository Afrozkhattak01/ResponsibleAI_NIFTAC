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


async def test_super_admin_sets_and_clears_department_alert_webhook(client, admin_headers, department):
    resp = await client.patch(
        f"/api/v1/departments/{department.id}",
        json={"alert_webhook_url": "https://hooks.example/abc"},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["alert_webhook_configured"] is True
    assert body["name"] == department.name  # a partial update leaves other fields alone
    assert "alert_webhook_url" not in body  # the URL is a credential; never echoed back

    cleared = await client.patch(
        f"/api/v1/departments/{department.id}", json={"alert_webhook_url": ""}, headers=admin_headers
    )
    assert cleared.json()["alert_webhook_configured"] is False


async def test_department_alert_webhook_must_be_http(client, admin_headers, department):
    resp = await client.patch(
        f"/api/v1/departments/{department.id}", json={"alert_webhook_url": "file:///etc/passwd"},
        headers=admin_headers,
    )
    assert resp.status_code == 422


async def test_update_unknown_department_returns_404(client, admin_headers):
    resp = await client.patch(
        "/api/v1/departments/11111111-1111-1111-1111-111111111111", json={"name": "X"}, headers=admin_headers
    )
    assert resp.status_code == 404
