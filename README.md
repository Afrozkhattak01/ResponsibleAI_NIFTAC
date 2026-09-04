# AI Usage & Organizational Data Leakage Monitoring System

Detects when employees paste organization-sensitive text (names, project
codenames, structured IDs, or semantically sensitive content) into AI
tools — browser-based (ChatGPT, Claude, Gemini, Copilot, Perplexity,
DeepSeek) today, desktop AI tools are detected as installed but their
typed content isn't captured yet (see **Known limitations** below). Flags
are shown on an admin dashboard, scoped by department (RBAC), never
blocked — this is a detect-and-report tool, not a filter.

## Architecture at a glance

| Component | Path | What it is |
|---|---|---|
| Backend | `backend/` | FastAPI + SQLAlchemy (async) + TimescaleDB. RBAC, detection-adjacent endpoints, signed gazetteer updates, retention/bulletin background jobs. |
| Endpoint agent | `agent/` | Go, runs as a Windows service. Evidence-based AI-tool discovery, two-stage PII detection pipeline, local capture API. |
| Dashboard | `dashboard/` | React + Vite SPA, served as static assets by the backend in production. |
| Browser extension | `browser-extension/` | Manifest V3 (Chromium + Firefox variants). Relays candidate text from AI chat sites to the local agent. |
| Local LLM | Ollama | Used by both the agent (Stage 2 detection, discovery classification) and the backend (on-demand "Explain" + periodic Insight bulletins). |
| Deployment | `installer/`, `deploy/` | Windows agent installer (Inno Setup) and GPO/Intune fleet-rollout scripts. |

Full technical detail lives in the 4 companion documents (implementation
reference, plain-language overview, developer onboarding, 5-PC rollout
guide) generated alongside this project — ask for links if you don't have
them handy.

## Prerequisites

- **Docker Desktop** (for the backend + database — by far the fastest way to run this)
- **Node.js 20+** (dashboard, browser extension)
- **Go 1.26+** (only if you're building/running the agent outside Docker)
- **Python 3.13** (only if you're running the backend outside Docker)
- **[Ollama](https://ollama.com/download)**, with at least one model pulled — e.g. `ollama pull llama3.2:3b`. Without it, detection still catches clear-cut matches (names, structured IDs); only the semantic "borderline text" escalation and the admin-side "Explain"/bulletins won't work.

## Quick start (Docker Compose — recommended)

```bash
cp .env.example .env
```

Edit `.env` and set real values for `DB_PASSWORD`, `JWT_SECRET`, and
`ENROLLMENT_KEY` (any long random strings for local use). Optionally add
`INSIGHT_LLM_MODEL=<model you actually pulled>` if it isn't `llama3.1:8b`.

```bash
docker compose up -d postgres api
docker exec $(docker compose ps -q api) python seed_dev.py
```

That last command creates the first Super Admin: **username `admin`,
password `admin123`** — you'll be forced to change it on first login.

By default `postgres` and `api` publish **no host ports** (only Caddy is
meant to be reachable in production). For local dashboard access, add a
`docker-compose.override.yml` next to `docker-compose.yml`:

```yaml
services:
  api:
    ports:
      - "8000:8000"
```

then `docker compose up -d api` again to pick it up. Remove this file (or
just don't create it) for anything beyond local testing.

## Running the dashboard

```bash
cd dashboard
npm install
npm run dev
```

Opens on `http://localhost:5173`, proxying `/api` to `http://localhost:8000`
(see `dashboard/vite.config.js` if your backend is elsewhere). Log in with
the credentials above.

## Running the agent (on a real Windows machine, for testing)

```bash
cd agent
go build -o agent.exe .
```

```powershell
$env:AGENT_SERVER_URL = "http://localhost:8000"
$env:AGENT_ENROLLMENT_KEY = "<your ENROLLMENT_KEY from .env>"
$env:AGENT_PC_NAME = $env:COMPUTERNAME
.\agent.exe -config .\testrun\agent.json -ollama-model llama3.2:3b -interval 2m
```

This runs the agent in console/interactive mode (Ctrl+C to stop) — no
admin rights or Windows service registration needed for local testing.
`-config` points it at a throwaway local config file so it doesn't touch
`%ProgramData%`. Drop `-interval 2m` (default is 20m) for faster feedback
while testing.

For a **real production install**, use `installer/agent.iss` (see its
header comment to build the installer, and `deploy/README.md` for a silent
GPO/Intune-style rollout across many machines) — that registers a real,
tamper-resistant Windows service instead.

## Loading the browser extension (local testing)

1. `chrome://extensions` → enable **Developer mode** → **Load unpacked** → select `browser-extension/`.
2. Open the extension's service worker console (click "service worker" on its card) and run:
   ```js
   chrome.storage.local.set({localCaptureToken: "<local_capture_token from your agent's config file>"})
   ```
   (Production deployments push this via enterprise policy instead — see `deploy/README.md`. The console command is a dev-only fallback.)
3. Open ChatGPT/Claude/Gemini, type a sentence containing a name you've added to the dashboard's Configuration → Personnel list, and submit it.
4. Check the dashboard's **PII Leakage Board** — it should appear within seconds.

For Firefox, use `manifest.firefox.json` in place of `manifest.json` when loading.

## Running the tests

```bash
# Backend (needs a reachable Postgres/TimescaleDB — see backend/config.py's default)
cd backend && pip install -r requirements.txt -r requirements-dev.txt && pytest -q && ruff check .

# Agent
cd agent && go build ./... && go vet ./... && go test ./...

# Dashboard
cd dashboard && npm install && npm run build && npm run lint

# Browser extension
cd browser-extension && npm test
```

All four run automatically on every push via `.github/workflows/ci.yml`.

## Repository layout

```
backend/            FastAPI app — routers/, db_models.py, auth.py (RBAC), signing.py, retention.py, bulletins.py
agent/               Go endpoint agent — discovery/, pii/, captureapi/, gazetteer/, transport/, config/
dashboard/           React SPA
browser-extension/   MV3 extension (Chromium + Firefox manifests)
db/schema.sql        Full schema — idempotent, safe to re-run against a live database
installer/agent.iss  Windows agent installer (Inno Setup)
deploy/              GPO/Intune fleet-rollout scripts and guide
.github/workflows/   CI
docker-compose.yml, Dockerfile, Caddyfile   Production-shaped deployment
```

## Known limitations

- **AD / Azure AD / HRIS directory sync is not connected** — no real directory credentials are available in this environment. The schema and a manual entry path (dashboard → Configuration → Personnel & Projects) work today; live sync needs real credentials wired into a scheduled job.
- **Desktop AI tools (Cursor, Kiro, Windsurf, etc.) are detected as installed, but what's typed into them isn't captured** — only browser-based AI chat is covered by real text capture today. This is an architectural gap, not a configuration issue: it would require either a per-IDE plugin or TLS-interception infrastructure, neither of which is built yet.
- **mTLS is not implemented** — the system uses signed rotating bearer tokens instead (an intentional choice between the two options the spec allowed).
