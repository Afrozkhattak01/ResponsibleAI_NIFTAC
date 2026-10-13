from config import settings


async def _register(client, pc_name, department_id, user):
    resp = await client.post(
        "/api/v1/agent/register",
        json={
            "enrollment_key": settings.enrollment_key, "pc_name": pc_name, "os": "windows",
            "department_id": str(department_id) if department_id else None, "logged_in_user": user,
        },
    )
    return resp.json()


def _toggles(scope_type, scope_id, web=False):
    return {
        "scope_type": scope_type, "scope_id": scope_id, "web_extension_enabled": web,
        "desktop_discovery_enabled": True, "desktop_pii_monitoring_enabled": True,
    }


async def test_get_config_returns_none_when_unset(client, admin_headers, department):
    resp = await client.get(
        "/api/v1/config", params={"scope_type": "department", "scope_id": str(department.id)}, headers=admin_headers
    )
    assert resp.status_code == 200
    assert resp.json() is None


async def test_update_config_requires_can_configure(client, department_admin_headers, department):
    resp = await client.patch(
        "/api/v1/config",
        json={
            "scope_type": "department", "scope_id": str(department.id),
            "web_extension_enabled": False, "desktop_discovery_enabled": True, "desktop_pii_monitoring_enabled": True,
        },
        headers=department_admin_headers,
    )
    assert resp.status_code == 200


async def test_update_config_rejects_cross_department_write(client, admin_headers, department_admin_headers):
    other = await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)
    resp = await client.patch(
        "/api/v1/config",
        json={
            "scope_type": "department", "scope_id": other.json()["id"],
            "web_extension_enabled": False, "desktop_discovery_enabled": True, "desktop_pii_monitoring_enabled": True,
        },
        headers=department_admin_headers,
    )
    assert resp.status_code == 403


async def test_config_read_read_write_round_trips(client, admin_headers, department):
    write = {
        "scope_type": "department", "scope_id": str(department.id),
        "web_extension_enabled": False, "desktop_discovery_enabled": True, "desktop_pii_monitoring_enabled": False,
    }
    patch_resp = await client.patch("/api/v1/config", json=write, headers=admin_headers)
    assert patch_resp.status_code == 200

    get_resp = await client.get(
        "/api/v1/config", params={"scope_type": "department", "scope_id": str(department.id)}, headers=admin_headers
    )
    body = get_resp.json()
    assert body["web_extension_enabled"] is False
    assert body["desktop_pii_monitoring_enabled"] is False


async def test_config_change_writes_audit_log_entry(client, admin_headers, department):
    write = {
        "scope_type": "department", "scope_id": str(department.id),
        "web_extension_enabled": False, "desktop_discovery_enabled": True, "desktop_pii_monitoring_enabled": True,
    }
    await client.patch("/api/v1/config", json=write, headers=admin_headers)

    log = await client.get("/api/v1/config/audit-log", headers=admin_headers)
    assert log.status_code == 200
    entries = log.json()
    assert any(e["field_changed"] == "web_extension_enabled" and e["new_value"] == "False" for e in entries)


async def test_config_no_op_update_does_not_write_duplicate_audit_entries(client, admin_headers, department):
    write = {
        "scope_type": "department", "scope_id": str(department.id),
        "web_extension_enabled": True, "desktop_discovery_enabled": True, "desktop_pii_monitoring_enabled": True,
    }
    await client.patch("/api/v1/config", json=write, headers=admin_headers)  # creates with defaults, no prior value
    first_log = await client.get("/api/v1/config/audit-log", headers=admin_headers)
    first_count = len(first_log.json())

    await client.patch("/api/v1/config", json=write, headers=admin_headers)  # identical values again
    second_log = await client.get("/api/v1/config/audit-log", headers=admin_headers)
    assert len(second_log.json()) == first_count


async def test_config_audit_log_requires_auth(client):
    resp = await client.get("/api/v1/config/audit-log")
    assert resp.status_code == 401


async def test_department_admin_can_override_a_person_in_their_department(
    client, department_admin_headers, department
):
    await _register(client, "PC-ENG-001", department.id, "CORP\\alice")
    resp = await client.patch("/api/v1/config", json=_toggles("user", "CORP\\alice"), headers=department_admin_headers)
    assert resp.status_code == 200
    get = await client.get(
        "/api/v1/config", params={"scope_type": "user", "scope_id": "CORP\\alice"}, headers=department_admin_headers
    )
    assert get.status_code == 200


async def test_department_admin_cannot_override_a_person_outside_their_department(
    client, admin_headers, department_admin_headers
):
    other = (await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)).json()
    await _register(client, "PC-FIN-001", other["id"], "CORP\\bob")

    write = await client.patch("/api/v1/config", json=_toggles("user", "CORP\\bob"), headers=department_admin_headers)
    read = await client.get(
        "/api/v1/config", params={"scope_type": "user", "scope_id": "CORP\\bob"}, headers=department_admin_headers
    )
    unknown = await client.patch(
        "/api/v1/config", json=_toggles("user", "CORP\\nobody"), headers=department_admin_headers
    )
    assert write.status_code == 403
    assert read.status_code == 403
    assert unknown.status_code == 403


async def test_department_admin_audit_log_shows_only_their_department(
    client, admin_headers, department_admin_headers, department
):
    other = (await client.post("/api/v1/departments", json={"name": "Finance"}, headers=admin_headers)).json()
    await client.patch("/api/v1/config", json=_toggles("department", str(department.id)), headers=admin_headers)
    await client.patch("/api/v1/config", json=_toggles("department", other["id"]), headers=admin_headers)

    mine = (await client.get("/api/v1/config/audit-log", headers=department_admin_headers)).json()
    everything = (await client.get("/api/v1/config/audit-log", headers=admin_headers)).json()

    assert {e["scope_id"] for e in mine} == {str(department.id)}
    assert {e["scope_id"] for e in everything} == {str(department.id), other["id"]}
