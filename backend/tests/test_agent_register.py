import base64
import json

import pytest
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from sqlalchemy import select

import signing
from config import settings
from db import engine
from db_models import Endpoint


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
    return body, {"Authorization": f"Bearer {body['agent_token']}"}


async def test_register_with_valid_key_creates_endpoint_and_returns_token(client):
    resp = await client.post(
        "/api/v1/agent/register",
        json={"enrollment_key": settings.enrollment_key, "pc_name": "PC-ENG-014", "os": "windows"},
    )
    assert resp.status_code == 200
    body = resp.json()
    assert "agent_token" in body and len(body["agent_token"]) > 20
    assert "endpoint_id" in body
    assert body["signing_public_key"] == signing.public_key_b64

    async with engine.connect() as conn:
        result = await conn.execute(select(Endpoint.os, Endpoint.agent_token_hash).where(Endpoint.pc_name == "PC-ENG-014"))
        row = result.one()
    assert row.os == "windows"
    assert row.agent_token_hash != body["agent_token"]  # never stored plaintext


async def test_register_rejects_invalid_os(client):
    resp = await client.post(
        "/api/v1/agent/register",
        json={"enrollment_key": settings.enrollment_key, "pc_name": "PC-ENG-014", "os": "windows98"},
    )
    assert resp.status_code == 422


async def test_register_with_invalid_key_returns_401(client):
    resp = await client.post(
        "/api/v1/agent/register",
        json={"enrollment_key": "wrong-key", "pc_name": "PC-ENG-014", "os": "windows"},
    )
    assert resp.status_code == 401


async def test_register_same_pc_name_twice_reissues_token(client):
    first = await client.post(
        "/api/v1/agent/register",
        json={"enrollment_key": settings.enrollment_key, "pc_name": "PC-ENG-014", "os": "windows"},
    )
    second = await client.post(
        "/api/v1/agent/register",
        json={"enrollment_key": settings.enrollment_key, "pc_name": "PC-ENG-014", "os": "windows"},
    )
    assert first.status_code == 200
    assert second.status_code == 200
    assert first.json()["agent_token"] != second.json()["agent_token"]
    assert first.json()["endpoint_id"] == second.json()["endpoint_id"]


async def test_heartbeat_requires_agent_auth(client):
    resp = await client.post("/api/v1/heartbeat", json={"agent_version": "1.0.0"})
    assert resp.status_code == 401


async def test_heartbeat_updates_last_heartbeat_and_version(client):
    _body, headers = await register_agent(client)

    resp = await client.post("/api/v1/heartbeat", json={"agent_version": "0.2.0"}, headers=headers)
    assert resp.status_code == 200

    async with engine.connect() as conn:
        result = await conn.execute(select(Endpoint.agent_version, Endpoint.last_heartbeat).where(Endpoint.pc_name == "PC-ENG-014"))
        row = result.one()
    assert row.agent_version == "0.2.0"
    assert row.last_heartbeat is not None


async def test_rotate_token_requires_agent_auth(client):
    resp = await client.post("/api/v1/agent/rotate-token")
    assert resp.status_code == 401


async def test_rotate_token_issues_a_new_working_token(client):
    _body, headers = await register_agent(client)

    resp = await client.post("/api/v1/agent/rotate-token", headers=headers)
    assert resp.status_code == 200
    new_token = resp.json()["agent_token"]
    assert new_token and new_token != headers["Authorization"].split(" ")[1]

    new_headers = {"Authorization": f"Bearer {new_token}"}
    follow_up = await client.post("/api/v1/heartbeat", json={}, headers=new_headers)
    assert follow_up.status_code == 200


async def test_rotate_token_invalidates_the_old_token(client):
    _body, headers = await register_agent(client)

    await client.post("/api/v1/agent/rotate-token", headers=headers)

    stale = await client.post("/api/v1/heartbeat", json={}, headers=headers)
    assert stale.status_code == 401


async def test_gazetteer_pull_signature_verifies_against_the_response_body(client, admin_headers, department):
    _body, headers = await register_agent(client, department_id=department.id)

    resp = await client.get("/api/v1/gazetteer/pull", headers=headers)
    assert resp.status_code == 200

    sig_b64 = resp.headers["X-Signature"]
    public_key = Ed25519PublicKey.from_public_bytes(base64.b64decode(signing.public_key_b64))
    public_key.verify(base64.b64decode(sig_b64), resp.content)  # raises InvalidSignature on mismatch

    # And the body is exactly what's returned to the caller — verifying
    # against a re-serialized reconstruction (rather than the raw bytes)
    # would be the JSON-canonicalization trap this design avoids.
    assert json.loads(resp.content) == resp.json()


async def test_gazetteer_pull_signature_rejects_a_tampered_body(client):
    _body, headers = await register_agent(client)

    resp = await client.get("/api/v1/gazetteer/pull", headers=headers)
    sig_b64 = resp.headers["X-Signature"]
    tampered = resp.content + b" "

    public_key = Ed25519PublicKey.from_public_bytes(base64.b64decode(signing.public_key_b64))
    with pytest.raises(InvalidSignature):
        public_key.verify(base64.b64decode(sig_b64), tampered)


async def test_gazetteer_pull_requires_agent_auth(client):
    resp = await client.get("/api/v1/gazetteer/pull")
    assert resp.status_code == 401


async def test_gazetteer_pull_returns_personnel_projects_and_departments(client, admin_headers, department):
    await client.post(
        "/api/v1/gazetteer/personnel",
        json={"full_name": "Jane Doe", "department_id": str(department.id)},
        headers=admin_headers,
    )
    await client.post(
        "/api/v1/gazetteer/projects",
        json={"project_name": "Project Nightingale", "department_id": str(department.id)},
        headers=admin_headers,
    )
    await client.post(
        "/api/v1/structured-id-patterns",
        json={"label": "CNIC", "pattern": r"\d{5}-\d{7}-\d", "department_id": str(department.id)},
        headers=admin_headers,
    )

    _body, headers = await register_agent(client, department_id=department.id)
    resp = await client.get("/api/v1/gazetteer/pull", headers=headers)
    assert resp.status_code == 200
    data = resp.json()

    assert any(p["full_name"] == "Jane Doe" for p in data["personnel"])
    assert any(p["project_name"] == "Project Nightingale" for p in data["projects"])
    assert any(d["name"] == department.name for d in data["departments"])
    assert any(sp["label"] == "CNIC" and sp["pattern"] == r"\d{5}-\d{7}-\d" for sp in data["structured_id_patterns"])
