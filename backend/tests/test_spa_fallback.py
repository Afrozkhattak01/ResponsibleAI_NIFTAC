async def test_direct_navigation_to_spa_route_serves_index_html(client):
    resp = await client.get("/discovery")
    assert resp.status_code == 200
    assert "text/html" in resp.headers["content-type"]
    assert '<div id="root">' in resp.text


async def test_nested_spa_route_serves_index_html(client):
    resp = await client.get("/profiles/11111111-1111-1111-1111-111111111111")
    assert resp.status_code == 200
    assert '<div id="root">' in resp.text


async def test_real_built_asset_is_served_as_is(client):
    from main import _dashboard_dist

    js_asset = next((_dashboard_dist / "assets").glob("*.js"))

    resp = await client.get(f"/assets/{js_asset.name}")
    assert resp.status_code == 200
    assert "text/html" not in resp.headers["content-type"]


async def test_path_traversal_falls_back_to_index_html_not_source_file(client):
    resp = await client.get("/..%2Fmain.py")
    assert resp.status_code == 200
    assert '<div id="root">' in resp.text
    assert "FastAPI" not in resp.text
