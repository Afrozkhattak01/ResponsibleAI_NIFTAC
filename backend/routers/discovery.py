from fastapi import APIRouter, Depends, HTTPException, status
from sqlalchemy import delete, func, select
from sqlalchemy.dialects.postgresql import insert
from sqlalchemy.ext.asyncio import AsyncSession

from auth import AuthContext, require_agent, require_can_configure
from db import get_db
from db_models import AIProductCatalog, BrowserCoverage, Endpoint, EndpointInventory
from models import (
    BrowserCoverageSyncRequest,
    CatalogClassifyRequest,
    CatalogOut,
    CatalogOverrideRequest,
    InventorySyncRequest,
)

router = APIRouter(tags=["discovery"])


@router.post("/catalog/classify", response_model=CatalogOut)
async def classify_catalog_entry(
    payload: CatalogClassifyRequest,
    _endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    # Self-building catalog (PRD §6.1): the agent already ran its own local
    # Ollama evidence classification: bundled files / local API shape /
    # outbound hostname pattern (§TRD 3.3). The server just persists the
    # verdict, keyed by fingerprint, and reuses it fleet-wide from then on
    # — never re-classifies the same fingerprint twice.
    existing = await db.execute(select(AIProductCatalog).where(AIProductCatalog.fingerprint == payload.fingerprint))
    entry = existing.scalar_one_or_none()
    if entry is not None:
        return entry

    entry = AIProductCatalog(
        fingerprint=payload.fingerprint,
        fingerprint_type=payload.fingerprint_type,
        product_name_guess=payload.product_name_guess,
        category=payload.category,
        is_ai_product=payload.is_ai_product,
        confidence=payload.confidence,
    )
    db.add(entry)
    await db.commit()
    await db.refresh(entry)
    return entry


@router.patch("/catalog/{catalog_id}", response_model=CatalogOut)
async def override_catalog_entry(
    catalog_id: str,
    payload: CatalogOverrideRequest,
    _ctx: AuthContext = Depends(require_can_configure),
    db: AsyncSession = Depends(get_db),
):
    # The self-building catalog's local-Ollama classification is a
    # best-effort guess, not authoritative — a less mainstream tool the
    # model doesn't recognize by name/publisher alone can easily be
    # misclassified. This is how an admin corrects it fleet-wide: every
    # endpoint reporting this same fingerprint immediately reflects the
    # corrected verdict, since discovery/dashboard queries read
    # is_ai_product directly rather than re-deriving it.
    result = await db.execute(select(AIProductCatalog).where(AIProductCatalog.id == catalog_id))
    entry = result.scalar_one_or_none()
    if entry is None:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail="Catalog entry not found")

    entry.is_ai_product = payload.is_ai_product
    entry.admin_override = payload.is_ai_product
    entry.admin_reviewed = True
    if payload.product_name_guess is not None:
        entry.product_name_guess = payload.product_name_guess

    await db.commit()
    await db.refresh(entry)
    return entry


@router.post("/inventory/sync")
async def sync_inventory(
    payload: InventorySyncRequest,
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    if payload.agent_version:
        endpoint.agent_version = payload.agent_version

    for item in payload.items:
        catalog_result = await db.execute(
            select(AIProductCatalog.id).where(AIProductCatalog.fingerprint == item.fingerprint)
        )
        catalog_id = catalog_result.scalar_one_or_none()
        if catalog_id is None:
            # Not yet classified server-side (agent should call
            # /catalog/classify first) — nothing to attach to inventory yet.
            continue

        stmt = insert(EndpointInventory).values(
            endpoint_id=endpoint.id, catalog_id=catalog_id, detection_source=item.detection_source
        )
        stmt = stmt.on_conflict_do_update(
            index_elements=[EndpointInventory.endpoint_id, EndpointInventory.catalog_id],
            set_={"last_seen": stmt.excluded.last_seen, "detection_source": item.detection_source},
        )
        await db.execute(stmt)

    await db.commit()
    return {"status": "ok"}


@router.post("/browser-coverage/sync")
async def sync_browser_coverage(
    payload: BrowserCoverageSyncRequest,
    endpoint: Endpoint = Depends(require_agent),
    db: AsyncSession = Depends(get_db),
):
    # Each sync is the endpoint's full picture: browsers it no longer reports
    # (uninstalled) are dropped rather than left showing a stale state.
    reported = [item.browser_name for item in payload.coverage]
    await db.execute(
        delete(BrowserCoverage).where(
            BrowserCoverage.endpoint_id == endpoint.id, BrowserCoverage.browser_name.not_in(reported)
        )
    )
    for item in payload.coverage:
        values = {
            "coverage_state": item.coverage_state,
            "private_mode_gap": item.private_mode_gap,
            "extension_version": item.extension_version,
            "last_seen": item.last_seen,
            "updated_at": func.now(),
        }
        stmt = insert(BrowserCoverage).values(endpoint_id=endpoint.id, browser_name=item.browser_name, **values)
        stmt = stmt.on_conflict_do_update(
            index_elements=[BrowserCoverage.endpoint_id, BrowserCoverage.browser_name], set_=values
        )
        await db.execute(stmt)

    await db.commit()
    return {"status": "ok"}
