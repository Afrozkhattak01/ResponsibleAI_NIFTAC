from config import settings


async def register_agent(client, pc_name="PC-ENG-014", department_id=None):
    resp = await client.post(
        "/api/v1/agent/register",
        json={
            "enrollment_key": settings.enrollment_key,
            "pc_name": pc_name,
            "os": "windows",
            "department_id": str(department_id) if department_id else None,
        },
    )
    body = resp.json()
    return body["endpoint_id"], {"Authorization": f"Bearer {body['agent_token']}"}


async def test_classify_catalog_entry_requires_agent_auth(client):
    resp = await client.post(
        "/api/v1/catalog/classify",
        json={"fingerprint": "abc123", "fingerprint_type": "binary_hash", "is_ai_product": True},
    )
    assert resp.status_code == 401


async def test_classify_catalog_entry_creates_new_entry(client):
    _endpoint_id, headers = await register_agent(client)
    resp = await client.post(
        "/api/v1/catalog/classify",
        json={
            "fingerprint": "sha256:abc123",
            "fingerprint_type": "binary_hash",
            "product_name_guess": "Ollama",
            "category": "local-model-runtime",
            "is_ai_product": True,
            "confidence": "high",
        },
        headers=headers,
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["is_ai_product"] is True
    assert body["fingerprint"] == "sha256:abc123"


async def test_classify_catalog_entry_reuses_existing_fingerprint(client):
    _endpoint_id, headers = await register_agent(client)
    payload = {
        "fingerprint": "sha256:abc123",
        "fingerprint_type": "binary_hash",
        "product_name_guess": "Ollama",
        "is_ai_product": True,
    }
    first = await client.post("/api/v1/catalog/classify", json=payload, headers=headers)
    second = await client.post("/api/v1/catalog/classify", json=payload, headers=headers)
    assert first.json()["id"] == second.json()["id"]  # never re-classified, reused fleet-wide


async def test_override_catalog_entry_corrects_misclassification(client, admin_headers):
    _endpoint_id, headers = await register_agent(client)
    classify = await client.post(
        "/api/v1/catalog/classify",
        json={
            "fingerprint": "sha256:kiro",
            "fingerprint_type": "binary_hash",
            "product_name_guess": "Kiro (User)",
            "is_ai_product": False,
            "confidence": "low",
        },
        headers=headers,
    )
    catalog_id = classify.json()["id"]

    resp = await client.patch(
        f"/api/v1/catalog/{catalog_id}",
        json={"is_ai_product": True, "product_name_guess": "Kiro"},
        headers=admin_headers,
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["is_ai_product"] is True
    assert body["admin_override"] is True
    assert body["admin_reviewed"] is True
    assert body["product_name_guess"] == "Kiro"


async def test_override_catalog_entry_rejects_admin_without_can_configure(
    client, admin_headers, department_admin_headers, department_admin_user
):
    _endpoint_id, headers = await register_agent(client)
    classify = await client.post(
        "/api/v1/catalog/classify",
        json={"fingerprint": "sha256:kiro2", "fingerprint_type": "binary_hash", "is_ai_product": False},
        headers=headers,
    )
    catalog_id = classify.json()["id"]

    await client.patch(
        f"/api/v1/admins/{department_admin_user.id}/permissions",
        json={"can_configure": False},
        headers=admin_headers,
    )

    resp = await client.patch(
        f"/api/v1/catalog/{catalog_id}",
        json={"is_ai_product": True},
        headers=department_admin_headers,
    )
    assert resp.status_code == 403


async def test_override_catalog_entry_returns_404_for_unknown_id(client, admin_headers):
    resp = await client.patch(
        "/api/v1/catalog/11111111-1111-1111-1111-111111111111",
        json={"is_ai_product": True},
        headers=admin_headers,
    )
    assert resp.status_code == 404


async def test_inventory_sync_requires_agent_auth(client):
    resp = await client.post("/api/v1/inventory/sync", json={"items": []})
    assert resp.status_code == 401


async def test_inventory_sync_attaches_classified_items_to_endpoint(client, admin_headers, department):
    endpoint_id, headers = await register_agent(client, department_id=department.id)

    classify = await client.post(
        "/api/v1/catalog/classify",
        json={"fingerprint": "sha256:abc123", "fingerprint_type": "binary_hash", "product_name_guess": "Ollama", "is_ai_product": True},
        headers=headers,
    )
    assert classify.status_code == 200

    resp = await client.post(
        "/api/v1/inventory/sync",
        json={"agent_version": "0.1.0", "items": [{"fingerprint": "sha256:abc123", "detection_source": "local_agent"}]},
        headers=headers,
    )
    assert resp.status_code == 200

    profile = await client.get(f"/api/v1/endpoints/{endpoint_id}", headers=admin_headers)
    assert profile.status_code == 200
    tools = profile.json()["discovered_tools"]
    assert any(t["tool_name"] == "Ollama" for t in tools)


async def test_inventory_sync_skips_unclassified_fingerprints_silently(client):
    _endpoint_id, headers = await register_agent(client)
    resp = await client.post(
        "/api/v1/inventory/sync",
        json={"items": [{"fingerprint": "never-classified", "detection_source": "local_agent"}]},
        headers=headers,
    )
    assert resp.status_code == 200  # doesn't error, just doesn't attach anything


async def test_discovery_stats_aggregates_across_endpoints(client, admin_headers, department):
    for pc in ("PC-A", "PC-B"):
        _endpoint_id, headers = await register_agent(client, pc_name=pc, department_id=department.id)
        await client.post(
            "/api/v1/catalog/classify",
            json={"fingerprint": "sha256:abc123", "fingerprint_type": "binary_hash", "product_name_guess": "Ollama", "is_ai_product": True},
            headers=headers,
        )
        await client.post(
            "/api/v1/inventory/sync",
            json={"items": [{"fingerprint": "sha256:abc123", "detection_source": "local_agent"}]},
            headers=headers,
        )

    resp = await client.get("/api/v1/discovery/stats", headers=admin_headers)
    assert resp.status_code == 200
    stats = resp.json()
    assert len(stats) == 1
    assert stats[0]["endpoint_count"] == 2


async def test_browser_coverage_sync_requires_agent_auth(client):
    resp = await client.post("/api/v1/browser-coverage/sync", json={"coverage": []})
    assert resp.status_code == 401


async def test_browser_coverage_sync_persists_state(client, admin_headers):
    endpoint_id, headers = await register_agent(client)
    resp = await client.post(
        "/api/v1/browser-coverage/sync",
        json={"coverage": [{"browser_name": "chrome", "coverage_state": "full", "private_mode_gap": True}]},
        headers=headers,
    )
    assert resp.status_code == 200

    profile = await client.get(f"/api/v1/endpoints/{endpoint_id}", headers=admin_headers)
    coverage = profile.json()["browser_coverage"]
    assert coverage[0]["browser_name"] == "chrome"
    assert coverage[0]["private_mode_gap"] is True


async def test_endpoint_profile_lists_only_ai_products(client, admin_headers):
    endpoint_id, headers = await register_agent(client)
    for fingerprint, is_ai in (("fp-ai", True), ("fp-plain", False)):
        await client.post(
            "/api/v1/catalog/classify",
            json={"fingerprint": fingerprint, "fingerprint_type": "binary_hash", "is_ai_product": is_ai,
                  "product_name_guess": fingerprint},
            headers=headers,
        )
    await client.post(
        "/api/v1/inventory/sync",
        json={"items": [{"fingerprint": "fp-ai", "detection_source": "local_agent"},
                        {"fingerprint": "fp-plain", "detection_source": "local_agent"}]},
        headers=headers,
    )

    profile = (await client.get(f"/api/v1/endpoints/{endpoint_id}", headers=admin_headers)).json()
    assert [t["tool_name"] for t in profile["discovered_tools"]] == ["fp-ai"]


async def test_browser_coverage_sync_is_a_snapshot_with_extension_details(client, admin_headers):
    endpoint_id, headers = await register_agent(client)
    await client.post(
        "/api/v1/browser-coverage/sync",
        json={"coverage": [
            {"browser_name": "Chrome", "coverage_state": "active", "extension_version": "0.2.0",
             "last_seen": "2026-10-13T08:00:00Z"},
            {"browser_name": "Firefox", "coverage_state": "not_seen"},
        ]},
        headers=headers,
    )
    await client.post(
        "/api/v1/browser-coverage/sync",
        json={"coverage": [{"browser_name": "Chrome", "coverage_state": "no_token", "extension_version": "0.2.0"}]},
        headers=headers,
    )

    profile = (await client.get(f"/api/v1/endpoints/{endpoint_id}", headers=admin_headers)).json()
    assert [(c["browser_name"], c["coverage_state"]) for c in profile["browser_coverage"]] == [("Chrome", "no_token")]
    assert profile["browser_coverage"][0]["extension_version"] == "0.2.0"
    assert profile["coverage_issues"] == 1

    listing = (await client.get("/api/v1/endpoints", headers=admin_headers)).json()
    assert listing[0]["coverage_issues"] == 1


async def test_browser_coverage_sync_rejects_unknown_state(client):
    _endpoint_id, headers = await register_agent(client)
    resp = await client.post(
        "/api/v1/browser-coverage/sync",
        json={"coverage": [{"browser_name": "Chrome", "coverage_state": "great"}]},
        headers=headers,
    )
    assert resp.status_code == 422
