from fastapi import APIRouter, Query, WebSocket, WebSocketDisconnect
from fastapi.exceptions import HTTPException

from auth import decode_access_token
from ws_manager import manager

router = APIRouter(tags=["ws"])


@router.websocket("/ws/pii-events")
async def pii_events_ws(websocket: WebSocket, token: str = Query(...)):
    # Browsers can't set custom headers on a WebSocket handshake, so the
    # admin JWT travels as a query param here instead of Authorization —
    # same token, same validation as every other admin-only endpoint.
    try:
        ctx = decode_access_token(token)
    except HTTPException:
        await websocket.close(code=4401)
        return
    if ctx.must_change_password:
        await websocket.close(code=4403)
        return

    await websocket.accept()
    manager.connect(websocket, ctx.role, ctx.department_id)
    try:
        while True:
            await websocket.receive_text()  # connection stays open; client sends nothing meaningful
    except WebSocketDisconnect:
        manager.disconnect(websocket)
