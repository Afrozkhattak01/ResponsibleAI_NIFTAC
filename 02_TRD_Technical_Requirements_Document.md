# Technical Requirements Document (TRD)
## AI Usage & Organizational Data Leakage Monitoring System

**Version:** 1.1 | **Status:** As-built

> v1.0 was the pre-implementation specification. This revision records what
> was actually built, which option was taken where the spec offered a choice,
> and what remains unimplemented. Deviations are listed in §9.

---

## 1. System Architecture Overview

```
┌───────────────────────────────────────────────────┐
│  Endpoint (x100+) — ONE installed application       │
│   - Local Agent (Go/Rust background service)         │
│   - Ollama (small model, auto-installed)              │
│   - Browser Extension (Manifest V3 / WebExtensions)   │
│   ALL COMPONENTS → outbound-only HTTPS                │
└──────────────────────┬──────────────────────────────┘
                        │ TLS 1.3, flagged events + inventory only
                        ▼
        ┌───────────────────────────────────────┐
        │   Central Server (Admin PC, on-prem)     │
        │   - Ingestion API                        │
        │   - Dashboard API (role/dept scoped)      │
        │   - PostgreSQL + TimescaleDB (local only) │
        │   - Ollama (larger model, Insight LLM)    │
        └──────────────────┬────────────────────────┘
                            ▼
        ┌───────────────────────────────────────┐
        │   Admin Dashboard (React, single login)  │
        └───────────────────────────────────────┘
```

## 2. Tech Stack

| Layer | Technology | Rationale |
|---|---|---|
| Endpoint agent | **Go 1.26** (Rust not taken), compiled binary, OS-native service (Windows Service / launchd / systemd) | Small footprint, low resource overhead, cross-platform. |
| Endpoint OS instrumentation | Windows: ETW + UI Automation. macOS: Endpoint Security Framework (signed/notarized extension, requires Apple Developer Program, $99/yr). Ubuntu: auditd/eBPF + browser-extension-led coverage. | Official, documented OS APIs — same class used by legitimate EDR tools. |
| Local fuzzy-match (Stage 1) | Levenshtein/Jaro-Winkler or token-set-ratio library | Fast, deterministic, no ML required. |
| Local semantic classification (Stage 2, endpoint) | Ollama running Llama 3.2 3B Instruct (Q4_K_M quantized) | Free, fully local, no per-token cost, adequate accuracy/resource balance for zero-shot classification. |
| Admin-side Insight LLM | Ollama running Llama 3.1 8B Instruct or Mistral 7B Instruct (quantized) | Larger, affordable since it runs once centrally, not per-endpoint. |
| Browser extension | Manifest V3 (Chrome/Edge/Chromium-derivatives), WebExtensions API (Firefox) | Standard cross-browser extension frameworks. |
| Transport | HTTPS/TLS 1.3, **signed rotating bearer tokens** (mTLS not implemented — see §9) | Outbound-only from endpoints; no inbound ports opened. |
| Message queue (ingestion) | **Not implemented.** Ingestion writes straight to TimescaleDB | Deferred: at 100 endpoints the write volume does not justify a broker. The endpoint-side SQLite queue already absorbs outages, which was the main durability concern. |
| Central server API | **Python 3.13 + FastAPI 0.115** (Go not taken) | Ingestion + dashboard API layer. SQLAlchemy 2.0 async ORM over asyncpg. |
| Database | PostgreSQL + TimescaleDB extension | Relational metadata + time-series event/graphing data, single local instance. |
| Dashboard frontend | **React 19 + JavaScript (JSX)**, Vite 8, Tailwind 4 | Component-based UI, matches role/department-scoped view requirements. **TypeScript was not adopted** — the app is plain JSX; `@types/*` are present only for editor hints. |
| Charts/visualization | **Recharts 3** (D3 not taken) | Trend bands on the PII board. The discovery board uses a CSS coverage matrix, not a chart. |
| Real-time updates | **WebSocket** (SSE not taken) — `/api/v1/ws/pii-events` | Live alert feed, department-scoped server-side per connection. |
| Local offline buffering (endpoint) | Embedded SQLite | Queues flagged events/inventory diffs if network is down; not a general local log store. |
| Deployment (backend) | Docker Compose (Postgres, TimescaleDB, ingestion API, queue, dashboard) on admin machine | Reproducible, scalable path to Kubernetes if needed later. |
| Deployment (endpoint) | MSI/PKG/DEB installer via Group Policy/Intune/SCCM | Existing enterprise deployment tooling, no new infrastructure. |
| Personnel/department source | Active Directory (LDAPS) or Azure AD (Microsoft Graph API), or HRIS API | Automated sync, not manual list maintenance. |

## 3. Detection Engine — Technical Design

### 3.1 Stage 1 (Deterministic)
- Gazetteer fuzzy-match against personnel names, project names/codenames, department names (Levenshtein/token-based similarity).
- Regex-based structured identifier detection (e.g., national ID formats such as CNIC `XXXXX-XXXXXXX-X`, employee ID formats) — org-specific formats supplied during setup.
- Runs on all captured input; near-zero computational cost.

### 3.2 Stage 2 (Probabilistic, Local LLM)
- Triggered only on borderline Stage 1 matches or substantive unmatched text (>15-20 words).
- Ollama REST API call (`POST http://127.0.0.1:11434/api/generate`), constrained JSON output, low token count for latency control.
- Prompt includes department context (name + short description) for semantic association judgment.
- Confidence threshold configurable (default: medium).

### 3.3 Discovery Classification (List-Free)
- Evidence extraction (not name-matching): bundled AI runtime artifacts, local OpenAI-compatible API shape, outbound LLM-provider hostname patterns, metadata/string scan (local); chat-schema network requests, SSE streaming, chat-UI DOM patterns (browser).
- Local Ollama zero-shot classification over the evidence set, not the product name.
- Result cached (keyed by binary hash / domain) in a self-building catalog, synced centrally, reused fleet-wide.

## 4. API Surface

All routes are prefixed `/api/v1`. Two auth realms, never interchangeable: an
agent bearer token is rejected on every dashboard route and an admin JWT is
rejected on every ingestion route (both return 401).

### 4.1 Ingestion API (agent/extension → server; signed rotating bearer token)

| Endpoint | Method | Purpose |
|---|---|---|
| `/agent/register` | POST | Enrol an endpoint with the shared enrollment key; returns endpoint id, agent token, and the Ed25519 public key the agent pins (TOFU) |
| `/agent/rotate-token` | POST | Agent-initiated token rotation; the old token dies immediately, no grace overlap |
| `/heartbeat` | POST | Agent health ping, carries agent version |
| `/inventory/sync` | POST | Push discovery inventory diff |
| `/catalog/classify` | POST | Report a new AI-product classification (server persists the agent's local verdict; it does not re-classify) |
| `/events/pii` | POST | Push flagged sensitive-data event |
| `/browser-coverage/sync` | POST | Report per-browser coverage state |
| `/gazetteer/pull` | GET | Pull latest gazetteer; response body is Ed25519-signed in an `X-Signature` header |

### 4.2 Dashboard API (browser → server; JWT, server-enforced role/department scoping)

| Endpoint | Method | Purpose |
|---|---|---|
| `/health` | GET | Unauthenticated liveness probe |
| `/auth/login` | POST | Login; returns JWT carrying role + department scope |
| `/auth/change-password` | POST | Forced on first login while `must_change_password` is set |
| `/endpoints` | GET | List endpoints within caller's scope |
| `/endpoints/{id}` | GET | Endpoint profile: discovered tools, PII events, browser coverage, effective config |
| `/endpoints/{id}/department` | PATCH | Reassign an endpoint (Super Admin) |
| `/events/pii` | GET | PII Leakage Board, filterable by severity/category/source |
| `/events/pii/export` | GET | CSV export of the caller's scoped events |
| `/events/pii/{id}/review` | PATCH | Mark reviewed / false-positive |
| `/events/pii/{id}/explain` | POST | On-demand intent/sentiment explanation (cached on the row) |
| `/pii-board/trends` | GET | Daily counts by severity and category over N days |
| `/ws/pii-events` | WS | Live event push; JWT passed as a query param because browsers cannot set headers on a WS handshake |
| `/discovery/stats` | GET | Fleet-wide AI tool stats (filtered to `is_ai_product = true`) |
| `/discovery/tool/{catalog_id}/endpoints` | GET | Drill-down: endpoints running a given tool |
| `/catalog/{catalog_id}` | PATCH | Admin override of a classification verdict |
| `/gazetteer/personnel` | GET/POST | Personnel gazetteer |
| `/gazetteer/projects` | GET/POST | Project names and codenames |
| `/structured-id-patterns` | GET/POST/DELETE | Org-specific identifier regexes |
| `/insights` | GET | Insight LLM bulletins |
| `/departments` | GET/POST/PATCH | Super Admin only |
| `/admins` | GET/POST | Super Admin only |
| `/admins/{id}/permissions` | PATCH | Super Admin only — toggle `can_configure` |
| `/config` | GET/PATCH | Monitoring config; **requires `scope_type` + `scope_id`** query params |
| `/config/audit-log` | GET | Configuration change history |

### 4.3 Cross-cutting API behaviour

- **Rate limiting** — a single per-IP default of `120/minute` across every route (slowapi), sufficient at 100 endpoints checking in periodically.
- **JWT lifetime** — 480 minutes (8h), HS256.
- **Retention** — a background loop deletes raw flagged snippets older than `pii_retention_days` (default 90); sweep interval 24h.
- **Bulletins** — a second background loop generates per-department Insight bulletins every `bulletin_period_hours` (default 24).
- **Signing** — the Ed25519 private key lives on a dedicated Docker volume so it survives container recreation; agents pin the public key at enrolment, so a key reset would break signature verification fleet-wide.
- **SPA fallback** — in production FastAPI serves `dashboard/dist` and falls back to `index.html` for any unmatched path, so client-side routes survive a direct navigation or refresh.

## 5. Network & Connectivity

- Endpoints connect outbound-only (HTTPS/443) to the central server's internal hostname — no inbound ports, no firewall rule changes expected on single-site networks with standard VLAN routing.
- Fallback pattern for genuinely isolated network segments: local relay/ingestion node syncing to the central server on a permitted channel.

## 6. Third-Party/Vendor Dependencies

- Ollama (open source, self-hosted inference runtime).
- Llama 3.2 3B / Llama 3.1 8B / Mistral 7B model weights (open weights, free).
- Chromium enterprise policy engine (Chrome, Edge, Brave, Comet — force-install and management).
- Firefox enterprise policy engine (`policies.json`).
- Active Directory (LDAPS) or Microsoft Graph API (Azure AD) or HRIS vendor API.

## 7. Infrastructure Requirements

- Admin PC/server: sufficient RAM to run two concurrent Ollama model instances (small classification model + larger insight model) plus PostgreSQL/TimescaleDB and the dashboard/API stack — recommend minimum 16GB RAM, more if the insight model is 8B-class.
- Endpoint PCs: minimum ~4GB free RAM headroom for the local agent + small Ollama model (Llama 3.2 3B ≈ 2-4GB working set).
- Docker/Docker Compose on the admin machine for backend stack reproducibility.

## 8. Frontend Architecture

The dashboard is a React 19 SPA built by Vite 8. In development it runs on
`:5173` and proxies `/api` to the backend; in production it is built to
`dashboard/dist` and served as static assets by FastAPI itself (see §4.3), so
there is no separate web server to deploy.

| Concern | Approach |
|---|---|
| Routing | `react-router-dom` 7, with a `Layout` shell holding the sticky nav and an `<Outlet/>` |
| State | Local component state only — no Redux/Zustand. Server data is fetched per page; the WebSocket prepends live events to the PII board's list |
| Auth | JWT in `localStorage`, attached by a shared `request()` helper in `src/lib/api.js`; role and department scope are read from the token for UI gating only — **every scope decision is re-enforced server-side** |
| Styling | CSS custom properties in `src/index.css`, not utility classes. Tailwind is still imported for its preflight reset; the component styles are hand-written against the token set |
| Charts | Recharts, restyled to the token palette |
| Linting | oxlint |

**Design tokens and interaction rules are specified in
[`04_UI_UX_Brief.md`](04_UI_UX_Brief.md)** — palette, type scale, geometry,
motion, component inventory, and the accessibility decisions behind them. That
document is the reference for any new screen.

One implementation note worth carrying forward: custom class names must not
collide with Tailwind utility names. A table styled `.grid` inherited
Tailwind's `display: grid` and stopped laying out as a table, because the
custom rule never declared `display` and so never overrode it. Application
classes are now prefixed or compound (`.data-grid`, `.board-foot`,
`.config-head`).

## 9. Deviations from the v1.0 Specification

Recorded so the gap between spec and build is explicit rather than discovered later.

| # | v1.0 said | As built | Why |
|---|---|---|---|
| 1 | "mutual TLS **or** signed rotating token auth" | Signed rotating bearer tokens | The spec permitted either. Tokens avoid running a PKI and per-endpoint certificate issuance/renewal; rotation bounds the value of a leaked token. |
| 2 | Message queue (NATS/RabbitMQ) between ingestion and processing | None — direct writes to TimescaleDB | Not justified at 100 endpoints. The agent's embedded SQLite queue already covers the outage case. |
| 3 | React + **TypeScript** | React + plain JSX | Not adopted. This is a genuine gap, not a considered trade — the API response shapes are unchecked at the boundary. |
| 4 | AD / Azure AD / HRIS directory sync | Not connected | No directory credentials exist in this environment. The schema and the manual entry path both work; live sync needs credentials wired into a scheduled job. `/gazetteer/sync/trigger` from the v1.0 API table **does not exist**. |
| 5 | Desktop AI tools monitored for typed content | Detected as installed only; typed content not captured | Architectural, not configuration: it needs per-IDE plugins or TLS interception, neither of which is built. Browser-based AI chat is fully covered. |
| 6 | Organisation-wide monitoring config | Department- and user-scoped only | `ScopeType` is `department` or `user`. The Configuration screen shows built-in defaults read-only when no department is selected. |
| 7 | — | Endpoint department assignment cannot be cleared | `EndpointDepartmentUpdate.department_id` is a required non-nullable UUID. Making it nullable is a one-line change if unassignment is wanted. |

### 9.1 Known operational hazards

- **The backend test suite truncates whatever database `DATABASE_URL` points at.**
  `backend/tests/conftest.py` runs `TRUNCATE` across all 12 tables in an
  `autouse` fixture. Run inside the API container — where `DATABASE_URL` is the
  live database — it destroys production data. There is no guard. A conftest
  assertion refusing any database whose name does not end `_test` would close this.
- **`ai_tool` resolves at ingest, not on read.** An event whose fingerprint is
  not yet in `ai_product_catalog` stores a null tool and stays null after the
  catalog is populated. `/inventory/sync` likewise silently skips unknown
  fingerprints while still returning `{"status":"ok"}`.
- **Per-cell "last sighting" is not exposed.** `EndpointInventory.last_seen`
  exists in the database but `/discovery/tool/{id}/endpoints` returns bare
  `EndpointProfile` rows, so the discovery matrix can only surface endpoint
  heartbeats.
