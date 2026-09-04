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
