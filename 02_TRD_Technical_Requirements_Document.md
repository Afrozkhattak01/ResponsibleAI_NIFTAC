# Technical Requirements Document (TRD)
## AI Usage & Organizational Data Leakage Monitoring System

**Version:** 1.0 | **Status:** Approved for Implementation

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
| Endpoint agent | Go or Rust, compiled binary, OS-native service (Windows Service / launchd / systemd) | Small footprint, low resource overhead, cross-platform. |
| Endpoint OS instrumentation | Windows: ETW + UI Automation. macOS: Endpoint Security Framework (signed/notarized extension, requires Apple Developer Program, $99/yr). Ubuntu: auditd/eBPF + browser-extension-led coverage. | Official, documented OS APIs — same class used by legitimate EDR tools. |
| Local fuzzy-match (Stage 1) | Levenshtein/Jaro-Winkler or token-set-ratio library | Fast, deterministic, no ML required. |
| Local semantic classification (Stage 2, endpoint) | Ollama running Llama 3.2 3B Instruct (Q4_K_M quantized) | Free, fully local, no per-token cost, adequate accuracy/resource balance for zero-shot classification. |
| Admin-side Insight LLM | Ollama running Llama 3.1 8B Instruct or Mistral 7B Instruct (quantized) | Larger, affordable since it runs once centrally, not per-endpoint. |
| Browser extension | Manifest V3 (Chrome/Edge/Chromium-derivatives), WebExtensions API (Firefox) | Standard cross-browser extension frameworks. |
| Transport | HTTPS/TLS 1.3, mutual TLS or signed rotating token auth | Outbound-only from endpoints; no inbound ports opened. |
| Message queue (ingestion) | NATS or RabbitMQ (Kafka only if scaling well beyond 100 endpoints) | Durable event buffering between ingestion and processing. |
| Central server API | Go (Gin/Fiber) or Python (FastAPI) | Ingestion + dashboard API layer. |
| Database | PostgreSQL + TimescaleDB extension | Relational metadata + time-series event/graphing data, single local instance. |
| Dashboard frontend | React + TypeScript | Component-based UI, matches role/department-scoped view requirements. |
| Charts/visualization | Recharts or D3.js | Heatmaps, trend graphs, discovery board charts. |
| Real-time updates | WebSocket or Server-Sent Events | Live alert feed. |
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

### 4.1 Ingestion API (agent/extension → server; mutual TLS or signed token auth)

| Endpoint | Method | Purpose |
|---|---|---|
| `/api/v1/heartbeat` | POST | Agent health ping |
| `/api/v1/inventory/sync` | POST | Push discovery inventory diff |
| `/api/v1/catalog/classify` | POST | Report new AI-product classification |
| `/api/v1/events/pii` | POST | Push flagged sensitive-data event |
| `/api/v1/browser-coverage/sync` | POST | Report per-browser coverage state |
| `/api/v1/gazetteer/pull` | GET | Agent pulls latest gazetteer/catalog versions |

### 4.2 Dashboard API (browser → server; session auth, server-enforced role/department scoping)

| Endpoint | Method | Purpose |
|---|---|---|
| `/api/v1/auth/login` | POST | Login, returns role + department scope |
| `/api/v1/endpoints` | GET | List endpoints within caller's scope |
| `/api/v1/endpoints/:id` | GET | Single endpoint profile |
| `/api/v1/events/pii` | GET | PII Leakage Board, filterable |
| `/api/v1/events/pii/:id/review` | PATCH | Mark reviewed/false-positive |
| `/api/v1/events/pii/:id/explain` | POST | On-demand intent/sentiment explanation (cached) |
| `/api/v1/discovery/stats` | GET | Fleet-wide AI tool usage stats |
| `/api/v1/discovery/tool/:catalog_id/endpoints` | GET | Drill-down: PCs using a given tool |
| `/api/v1/gazetteer/personnel` | GET/POST | View/edit personnel gazetteer (fallback path) |
| `/api/v1/gazetteer/sync/trigger` | POST | Manually trigger AD/HRIS sync |
| `/api/v1/insights` | GET | Insight LLM bulletins |
| `/api/v1/departments` | GET/POST/PATCH | Super Admin only |
| `/api/v1/admins` | GET/POST | Super Admin only |
| `/api/v1/admins/:id/permissions` | PATCH | Super Admin only — toggle `can_configure` |
| `/api/v1/config` | GET/PATCH | Monitoring config sliders |
| `/api/v1/config/audit-log` | GET | Configuration change history |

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
