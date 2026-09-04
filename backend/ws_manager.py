import logging

logger = logging.getLogger(__name__)


class ConnectionManager:
    """Tracks connected admin dashboard WebSocket clients and broadcasts
    newly ingested PII events to them (FR4.2: live push instead of
    poll-on-load). A single in-process list is enough at this scale —
    consistent with the guide's "no message queue" stance.

    Each connection is tagged with the caller's role/department at
    connect time, and broadcast() only delivers an event to connections
    that are allowed to see it — otherwise the live-push channel would
    leak cross-department data even though every REST endpoint enforces
    department scoping (Security Gate Checklist).
    """

    def __init__(self):
        self._connections: list[tuple] = []  # (websocket, role, department_id)

    def connect(self, websocket, role: str, department_id: str | None):
        self._connections.append((websocket, role, department_id))

    def disconnect(self, websocket):
        self._connections = [c for c in self._connections if c[0] is not websocket]

    def _can_see(self, role: str, department_id: str | None, event_department_id) -> bool:
        if role == "super_admin":
            return True
        if department_id is None or event_department_id is None:
            return False
        return str(department_id) == str(event_department_id)

    async def broadcast(self, message: dict):
        event_department_id = message.get("department_id")
        stale = []
        for ws, role, department_id in self._connections:
            if not self._can_see(role, department_id, event_department_id):
                continue
            try:
                await ws.send_json(message)
            except Exception:
                logger.warning("dropping unreachable websocket connection")
                stale.append(ws)
        for ws in stale:
            self.disconnect(ws)


# Single in-process instance shared by the WebSocket route (connects
# clients) and the events ingestion route (broadcasts new flags to them).
manager = ConnectionManager()
