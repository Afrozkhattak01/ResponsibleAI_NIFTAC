import json
from datetime import datetime, timezone

from fastapi import APIRouter, Depends, HTTPException, status
from fastapi.responses import Response
from sqlalchemy import select
from sqlalchemy.dialects.postgresql import insert
from sqlalchemy.ext.asyncio import AsyncSession

import signing
from auth import generate_agent_token, hash_token, require_agent
from config import settings
from db import get_db
from db_models import Department, Endpoint, GazetteerPersonnel, GazetteerProject, StructuredIdPattern
from models import AgentRegisterRequest, AgentRegisterResponse, AgentTokenRotateResponse, HeartbeatRequest

router = APIRouter(tags=["agent"])


@router.post("/agent/register", response_model=AgentRegisterResponse)
async def register(payload: AgentRegisterRequest, db: AsyncSession = Depends(get_db)):
    if payload.enrollment_key != settings.enrollment_key:
        raise HTTPException(status_code=status.HTTP_401_UNAUTHORIZED, detail="Invalid enrollment key")

    token = generate_agent_token()
    token_hash = hash_token(token)

    values = {
        "pc_name": payload.pc_name,
        "os": payload.os,
        "agent_token_hash": token_hash,
        "department_id": payload.department_id,
        "logged_in_user": payload.logged_in_user,
    }
    stmt = (
        insert(Endpoint)
        .values(**values)
        .on_conflict_do_update(index_elements=[Endpoint.pc_name], set_=values)
        .returning(Endpoint.id)
    )
    result = await db.execute(stmt)
    endpoint_id = result.scalar_one()
    await db.commit()

    return AgentRegisterResponse(endpoint_id=endpoint_id, agent_token=token, signing_public_key=signing.public_key_b64)


@router.post("/heartbeat")
async def heartbeat(
    payload: HeartbeatRequest,
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    endpoint.last_heartbeat = datetime.now(timezone.utc)
    if payload.agent_version:
        endpoint.agent_version = payload.agent_version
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
