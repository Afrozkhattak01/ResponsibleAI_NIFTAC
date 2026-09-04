import pytest

from ws_manager import ConnectionManager


class FakeWebSocket:
    def __init__(self, fail=False):
        self.sent = []
        self.fail = fail

    async def send_json(self, message):
        if self.fail:
            raise RuntimeError("connection closed")
        self.sent.append(message)


@pytest.fixture
def manager():
    return ConnectionManager()


async def test_broadcast_sends_to_all_connected_super_admins(manager):
    ws1, ws2 = FakeWebSocket(), FakeWebSocket()
    manager.connect(ws1, "super_admin", None)
    manager.connect(ws2, "super_admin", None)

    await manager.broadcast({"category": "personnel", "department_id": "dept-a"})

    assert ws1.sent == [{"category": "personnel", "department_id": "dept-a"}]
    assert ws2.sent == [{"category": "personnel", "department_id": "dept-a"}]


async def test_broadcast_with_no_connections_does_nothing(manager):
    await manager.broadcast({"category": "personnel", "department_id": "dept-a"})  # should not raise


async def test_disconnect_removes_client_from_future_broadcasts(manager):
    ws1, ws2 = FakeWebSocket(), FakeWebSocket()
    manager.connect(ws1, "super_admin", None)
    manager.connect(ws2, "super_admin", None)
    manager.disconnect(ws1)

    await manager.broadcast({"category": "project", "department_id": "dept-a"})

    assert ws1.sent == []
    assert ws2.sent == [{"category": "project", "department_id": "dept-a"}]


async def test_broadcast_drops_stale_connection_but_still_reaches_others(manager):
    healthy, stale = FakeWebSocket(), FakeWebSocket(fail=True)
    manager.connect(stale, "super_admin", None)
    manager.connect(healthy, "super_admin", None)

    await manager.broadcast({"category": "department", "department_id": "dept-a"})

    assert healthy.sent == [{"category": "department", "department_id": "dept-a"}]


async def test_broadcast_removes_stale_connection_so_it_is_not_retried_next_time(manager):
    healthy, stale = FakeWebSocket(), FakeWebSocket(fail=True)
    manager.connect(healthy, "super_admin", None)
    manager.connect(stale, "super_admin", None)

    await manager.broadcast({"category": "semantic", "department_id": "dept-a"})
    stale.fail = False  # if still connected, a second broadcast would now succeed
    await manager.broadcast({"category": "semantic-2", "department_id": "dept-a"})

    assert stale.sent == []  # never received anything — it was dropped after the first failure


async def test_disconnect_of_unknown_client_is_a_no_op(manager):
    ws = FakeWebSocket()
    manager.disconnect(ws)  # never connected — should not raise


async def test_department_admin_only_receives_own_department_events(manager):
    own_dept, other_dept = FakeWebSocket(), FakeWebSocket()
    manager.connect(own_dept, "admin", "dept-a")
    manager.connect(other_dept, "admin", "dept-b")

    await manager.broadcast({"category": "personnel", "department_id": "dept-a"})

    assert own_dept.sent == [{"category": "personnel", "department_id": "dept-a"}]
    assert other_dept.sent == []


async def test_department_admin_does_not_receive_events_with_no_department(manager):
    admin_ws = FakeWebSocket()
    manager.connect(admin_ws, "admin", "dept-a")

    await manager.broadcast({"category": "personnel", "department_id": None})

    assert admin_ws.sent == []


async def test_super_admin_receives_events_regardless_of_department(manager):
    super_admin_ws = FakeWebSocket()
    manager.connect(super_admin_ws, "super_admin", None)

    await manager.broadcast({"category": "personnel", "department_id": "dept-z"})

    assert super_admin_ws.sent == [{"category": "personnel", "department_id": "dept-z"}]
