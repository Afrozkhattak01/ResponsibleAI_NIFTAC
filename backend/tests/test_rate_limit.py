async def test_excessive_requests_are_rate_limited(client):
    # Security Gate Checklist: ingestion/dashboard APIs are rate-limited
    # per IP. The default is 120/minute; hammer past it on a cheap,
    # unauthenticated endpoint and confirm the 429 actually fires.
    statuses = [(await client.get("/api/v1/health")).status_code for _ in range(125)]
    assert 429 in statuses
