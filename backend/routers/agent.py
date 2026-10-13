import json
from datetime import datetime, timezone

from fastapi import APIRouter, Depends, HTTPException, status
from fastapi.responses import Response
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

import signing
from auth import generate_agent_token, hash_token, require_agent
from config import settings
from db import get_db
from db_models import Department, Endpoint, GazetteerPersonnel, GazetteerProject, StructuredIdPattern
from models import (
    AgentRegisterRequest,
    AgentRegisterResponse,
    AgentTokenRotateResponse,
    EffectiveConfig,
    HeartbeatRequest,
)
from routers.dashboard import effective_config

router = APIRouter(tags=["agent"])


@router.post("/agent/register", response_model=AgentRegisterResponse)
async def register(payload: AgentRegisterRequest, db: AsyncSession = Depends(get_db)):
    if payload.enrollment_key != settings.enrollment_key:
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Invalid enrollment key")

    token = generate_agent_token()
    token_hash = hash_token(token)

    # The enrollment key is shared by the whole fleet, so it can't prove which
    # PC is asking. Re-registering an already-enrolled PC name would hand its
    # identity (and its findings' attribution) to whoever holds the key, so it
    # is refused until an admin resets that endpoint's enrollment from the
    # dashboard (POST /endpoints/{id}/reset-enrollment).
    existing = (
        await db.execute(select(Endpoint).where(Endpoint.pc_name == payload.pc_name).with_for_update())
    ).scalar_one_or_none()

    if existing is None:
        endpoint = Endpoint(
            pc_name=payload.pc_name,
            os=payload.os,
            agent_token_hash=token_hash,
            department_id=payload.department_id,
            logged_in_user=payload.logged_in_user,
        )
        db.add(endpoint)
    elif existing.agent_token_hash is not None:
        raise HTTPException(
            status_code=status.HTTP_409_CONFLICT,
            detail=(
                f"A PC named {payload.pc_name!r} is already enrolled. An admin must reset its enrollment "
                "on the dashboard's endpoint page before it can enroll again."
            ),
        )
    else:
        endpoint = existing
        endpoint.os = payload.os
        endpoint.agent_token_hash = token_hash
        endpoint.logged_in_user = payload.logged_in_user
        # A department an admin assigned on the dashboard outlives the agent's
        # own (installer-supplied) value.
        if endpoint.department_id is None:
            endpoint.department_id = payload.department_id

    await db.flush()
    endpoint_id = endpoint.id
    await db.commit()

    return AgentRegisterResponse(endpoint_id=endpoint_id, agent_token=token, signing_public_key=signing.public_key_b64)


@router.post("/heartbeat")
async def heartbeat(
    payload: HeartbeatRequest,
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    now = datetime.now(timezone.utc)
    endpoint.last_heartbeat = now
    if payload.agent_version:
        endpoint.agent_version = payload.agent_version
    if payload.logged_in_user:
        endpoint.logged_in_user = payload.logged_in_user
    if payload.llm_status:
        endpoint.llm_status = payload.llm_status
        endpoint.llm_error = payload.llm_error
        endpoint.llm_checked_at = now
    endpoint.stage2_failures_total = (endpoint.stage2_failures_total or 0) + payload.stage2_failures
    await db.commit()
    return {"status": "ok"}


@router.post("/agent/rotate-token", response_model=AgentTokenRotateResponse)
async def rotate_token(
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    # TRD "mutual TLS or signed rotating token auth" — periodic rotation
    # (agent-initiated, on its own schedule) bounds how long a leaked
    # static bearer token stays useful, without the PKI/cert-issuance
    # infrastructure mTLS would need. The old token stops working the
    # instant this commits: there's no grace-period overlap, which is fine
    # since only this one agent process ever presents it, one request at a
    # time — not a shared credential racing concurrent callers.
    token = generate_agent_token()
    endpoint.agent_token_hash = hash_token(token)
    await db.commit()
    return AgentTokenRotateResponse(agent_token=token)


@router.get("/gazetteer/pull")
async def pull_gazetteer(
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    # Everything Stage 1/2 needs to run locally: personnel + project names
    # (fuzzy match) and department names + descriptions (exact match +
    # Stage 2 semantic context) — scoped to the endpoint's own department
    # plus anything with no department set (org-wide entries).
    personnel_result = await db.execute(
        select(GazetteerPersonnel).where(
            GazetteerPersonnel.active.is_(True),
            (GazetteerPersonnel.department_id == endpoint.department_id) | (GazetteerPersonnel.department_id.is_(None)),
        )
    )
    projects_result = await db.execute(
        select(GazetteerProject).where(
            (GazetteerProject.department_id == endpoint.department_id) | (GazetteerProject.department_id.is_(None))
        )
    )
    departments_result = await db.execute(select(Department))
    patterns_result = await db.execute(
        select(StructuredIdPattern).where(
            (StructuredIdPattern.department_id == endpoint.department_id)
            | (StructuredIdPattern.department_id.is_(None))
        )
    )

    payload = {
        "personnel": [{"full_name": p.full_name} for p in personnel_result.scalars().all()],
        "projects": [
            {"project_name": p.project_name, "codenames": p.codenames or []} for p in projects_result.scalars().all()
        ],
        "departments": [{"name": d.name, "description": d.description} for d in departments_result.scalars().all()],
        "structured_id_patterns": [
            {"label": p.label, "pattern": p.pattern} for p in patterns_result.scalars().all()
        ],
    }

    # Signed over these exact bytes (Security Gate Checklist: "signed/
    # verified gazetteer/catalog updates") — the agent verifies against the
    # raw response body it received, never a re-serialized reconstruction,
    # so there's no Python/Go JSON-canonicalization mismatch to worry about.
    body = json.dumps(payload).encode()
    return Response(content=body, media_type="application/json", headers={"X-Signature": signing.sign(body)})


@router.get("/agent/config", response_model=EffectiveConfig)
async def agent_config(
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    # The monitoring toggles an admin sets on the Configuration page, resolved
    # for this endpoint the same way the dashboard's endpoint profile shows
    # them (person override, then department default, then system default).
    # The agent pulls this every tick and enforces it locally.
    return await effective_config(db, endpoint)
