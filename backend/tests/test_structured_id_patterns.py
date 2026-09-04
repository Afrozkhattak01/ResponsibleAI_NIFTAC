async def test_add_pattern_requires_auth(client):
    resp = await client.post("/api/v1/structured-id-patterns", json={"label": "CNIC", "pattern": r"\d{5}-\d{7}-\d"})
    assert resp.status_code == 401


async def test_super_admin_adds_org_wide_pattern(client, admin_headers):
    resp = await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "CNIC", "pattern": r"\d{5}-\d{7}-\d"},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["label"] == "CNIC"
    assert body["pattern"] == r"\d{5}-\d{7}-\d"
    assert body["department_id"] is None


async def test_add_pattern_rejects_invalid_regex(client, admin_headers):
    resp = await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "Bad", "pattern": "("},
        headers=admin_headers,
    )
    assert resp.status_code == 422


async def test_admin_without_can_configure_cannot_add_pattern(
    client, admin_headers, department_admin_headers, department_admin_user
):
    await client.patch(
        f"/api/v1/admins/{department_admin_user.id}/permissions",
        json={"can_configure": False},
        headers=admin_headers,
    )

    resp = await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "CNIC", "pattern": r"\d{5}-\d{7}-\d", "department_id": str(department_admin_user.department_id)},
        headers=department_admin_headers,
    )
    assert resp.status_code == 403


async def test_admin_cannot_add_pattern_to_another_department(client, admin_headers, department_admin_headers):
    other = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    resp = await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "CNIC", "pattern": r"\d{5}-\d{7}-\d", "department_id": other.json()["id"]},
        headers=department_admin_headers,
    )
    assert resp.status_code == 403


async def test_list_patterns_includes_org_wide_and_own_department(client, admin_headers, department_admin_headers, department):
    await client.post(
        "/api/v1/structured-id-patterns", json={"label": "Org-wide ID", "pattern": r"\d+"}, headers=admin_headers
    )
    await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "Dept ID", "pattern": r"[A-Z]+", "department_id": str(department.id)},
        headers=admin_headers,
    )

    resp = await client.get("/api/v1/structured-id-patterns", headers=department_admin_headers)
    labels = {p["label"] for p in resp.json()}
    assert labels == {"Org-wide ID", "Dept ID"}


async def test_list_patterns_excludes_other_departments(client, admin_headers, department_admin_headers):
    other = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "Finance Only", "pattern": r"\d+", "department_id": other.json()["id"]},
        headers=admin_headers,
    )

    resp = await client.get("/api/v1/structured-id-patterns", headers=department_admin_headers)
    labels = {p["label"] for p in resp.json()}
    assert "Finance Only" not in labels


async def test_super_admin_deletes_pattern(client, admin_headers):
    created = await client.post(
        "/api/v1/structured-id-patterns", json={"label": "CNIC", "pattern": r"\d+"}, headers=admin_headers
    )
    pattern_id = created.json()["id"]

    resp = await client.delete(f"/api/v1/structured-id-patterns/{pattern_id}", headers=admin_headers)
    assert resp.status_code == 204

    listed = await client.get("/api/v1/structured-id-patterns", headers=admin_headers)
    assert all(p["id"] != pattern_id for p in listed.json())


async def test_delete_nonexistent_pattern_returns_404(client, admin_headers):
    resp = await client.delete(
        "/api/v1/structured-id-patterns/11111111-1111-1111-1111-111111111111", headers=admin_headers
    )
    assert resp.status_code == 404


async def test_admin_cannot_delete_another_departments_pattern(client, admin_headers, department_admin_headers):
    other = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    created = await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "Finance Only", "pattern": r"\d+", "department_id": other.json()["id"]},
        headers=admin_headers,
    )

    resp = await client.delete(
        f"/api/v1/structured-id-patterns/{created.json()['id']}", headers=department_admin_headers
    )
    assert resp.status_code == 403
