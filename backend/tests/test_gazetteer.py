async def test_add_personnel_requires_auth(client):
    resp = await client.post("/api/v1/gazetteer/personnel", json={"full_name": "Jane Doe"})
    assert resp.status_code == 401


async def test_super_admin_adds_personnel_to_any_department(client, admin_headers, department):
    resp = await client.post(
        "/api/v1/gazetteer/personnel",
        json={"full_name": "Jane Doe", "department_id": str(department.id)},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["full_name"] == "Jane Doe"
    assert body["source"] == "manual"
    assert body["active"] is True


async def test_admin_cannot_add_personnel_to_another_department(client, admin_headers, department_admin_headers):
    other = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    resp = await client.post(
        "/api/v1/gazetteer/personnel",
        json={"full_name": "Jane Doe", "department_id": other.json()["id"]},
        headers=department_admin_headers,
    )
    assert resp.status_code == 403


async def test_admin_adds_personnel_to_own_department(client, department_admin_headers, department):
    resp = await client.post(
        "/api/v1/gazetteer/personnel",
        json={"full_name": "Jane Doe", "department_id": str(department.id)},
        headers=department_admin_headers,
    )
    assert resp.status_code == 200


async def test_list_personnel_scoped_to_admins_department(client, admin_headers, department_admin_headers, department):
    other = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    await client.post(
        "/api/v1/gazetteer/personnel", json={"full_name": "In Scope", "department_id": str(department.id)}, headers=admin_headers
    )
    await client.post(
        "/api/v1/gazetteer/personnel", json={"full_name": "Out Of Scope", "department_id": other.json()["id"]}, headers=admin_headers
    )

    resp = await client.get("/api/v1/gazetteer/personnel", headers=department_admin_headers)
    names = [p["full_name"] for p in resp.json()]
    assert names == ["In Scope"]


async def test_add_project_with_codenames(client, admin_headers, department):
    resp = await client.post(
        "/api/v1/gazetteer/projects",
        json={"project_name": "Project Nightingale", "codenames": ["PN", "Nightbird"], "department_id": str(department.id)},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["codenames"] == ["PN", "Nightbird"]


async def test_list_projects_requires_auth(client):
    resp = await client.get("/api/v1/gazetteer/projects")
    assert resp.status_code == 401
