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
| Endpoint agent | `agent/` | Go, runs as a Windows service. Evidence-based AI-tool discovery via local LLM classification, two-stage PII detection pipeline, local capture API. |
| Dashboard | `dashboard/` | React + Vite SPA, served as static assets by the backend in production. |
| Browser extension | `browser-extension/` | Manifest V3 (Chromium + Firefox variants). Captures text submitted to AI chat sites and relays it to the local agent for PII detection. |
| Local LLM | Ollama | Used by the agent for AI-tool discovery classification and Stage 2 semantic PII detection, and by the backend for on-demand "Explain" and periodic Insight bulletins. |
| Deployment | `installer/`, `deploy/` | Windows agent installer (Inno Setup) and GPO/Intune fleet-rollout scripts. |

## Prerequisites

- **Docker Desktop** — for the backend + database (by far the fastest way to run this)
- **Node.js 20+** — dashboard and browser extension
- **Go 1.26+** — building/running the agent outside Docker
- **Python 3.13** — only if running the backend outside Docker
- **[Ollama](https://ollama.com/download)** with at least one model pulled. The agent uses Ollama to classify which installed apps are AI tools (without it, desktop AI discovery returns zero results). Any of these models work:

  ```bash
  ollama pull qwen3:8b       # recommended — good balance of speed and accuracy
  ollama pull hermes3        # alternative
  ollama pull llama3.2:3b    # lightweight option
  ```

## One-click startup (recommended)

The included startup script brings up all services with a single command:

```powershell
.\start.ps1
```

This will:
1. Start Docker Desktop if not running
2. Launch the PostgreSQL + API containers
3. Seed the database on first run (creates admin account)
4. Build and start the endpoint agent with the best available Ollama model
5. Start the dashboard dev server

To stop everything (data is preserved):

```powershell
.\start.ps1 -Stop
```

Or double-click `start.bat` to launch from File Explorer.

## Manual setup (step by step)

### 1. Configure environment

```bash
cp .env.example .env
```

Edit `.env` and set real values for `DB_PASSWORD`, `JWT_SECRET`, and
`ENROLLMENT_KEY`: random strings of at least 32 characters. The API refuses
to start while `JWT_SECRET` or `ENROLLMENT_KEY` is a placeholder or shorter
than that (`start.ps1` generates all three when it creates `.env`). Set
`INSIGHT_LLM_MODEL` to a model you have pulled (e.g. `INSIGHT_LLM_MODEL=hermes3:latest`)
if it isn't `llama3.1:8b`; otherwise **Explain** and Insight bulletins return
"Insight LLM is unavailable".

**Alerts (optional).** New findings appear live on the PII board, but only
for an admin who has it open. To be notified elsewhere, set any of these in
`.env` (see `.env.example`):

| Variable | Effect |
|---|---|
| `ALERT_WEBHOOK_URL` | Every finding is POSTed here as JSON with a `text` field (works with a Slack incoming webhook or a Teams Workflows webhook). This is also where findings from endpoints with no department go. |
| `ALERT_SYSLOG_HOST`, `ALERT_SYSLOG_PORT` | Every finding is sent as an RFC 5424 syslog message over UDP, for a SIEM. |
| `ALERT_INCLUDE_SNIPPET` | `true` adds the flagged text itself to alerts. Off by default: alerts name the PC, tool, category and severity only. |
| `DASHBOARD_URL` | Adds a link to the PII board to each alert. |

A super admin can also give each department its own webhook (Configuration →
Departments → Alerts); it receives that department's findings in addition to
the organisation-wide channel.

### 2. Start the backend

```bash
docker compose up -d postgres api
```

A `docker-compose.override.yml` is included that exposes the API on port
8000 for local access. On first run, seed the admin account:

```bash
docker exec $(docker compose ps -q api) python seed_dev.py
```

This creates: **username `admin`, password `admin123`** — you will be
forced to change it on first login.

### 3. Start the dashboard

```bash
cd dashboard
npm install
npm run dev
```

Opens on `http://localhost:5173`, proxying `/api` to `http://localhost:8000`.

### 4. Start the agent

```bash
cd agent
go build -o agent.exe .
```

```powershell
$env:AGENT_SERVER_URL = "http://localhost:8000"
$env:AGENT_ENROLLMENT_KEY = "<your ENROLLMENT_KEY from .env>"
$env:AGENT_PC_NAME = $env:COMPUTERNAME
.\agent.exe -config .\testrun\agent.json -ollama-model qwen3:8b -interval 2m
```

The agent enrolls with the backend, begins scanning for installed AI
tools, and opens a local capture API on `127.0.0.1:8734` for the browser
extension. The `-ollama-model` flag must match a model you have pulled
in Ollama — use `ollama list` to check.

For a **production install**, use `installer/agent.iss` (see its header
comment and `deploy/README.md` for silent GPO/Intune fleet rollout).

### 5. Load the browser extension

1. Open `chrome://extensions` → enable **Developer mode** → **Load unpacked** → select the `browser-extension/` folder.
2. Click **"service worker"** on the extension's card to open its DevTools console, then run:

   ```js
   chrome.storage.local.set({localCaptureToken: "<local_capture_token from agent/testrun/agent.json>"})
   ```

   The token value is in `agent/testrun/agent.json` under `local_capture_token`.
   Production deployments push this via enterprise policy instead.

3. Reload the extension after setting the token.

For Firefox, use `manifest.firefox.json` in place of `manifest.json`.

## End-to-end testing walkthrough

Once all services are running:

### Test 1 — Verify dashboard login

1. Open `http://localhost:5173` in your browser.
2. Log in with `admin` / `admin123` (or whatever you changed it to).
3. You should see the **Endpoints** page with your machine listed as "Reporting".

### Test 2 — AI tool discovery

1. Navigate to **System Discovery Board** in the dashboard.
2. The agent scans your installed applications and uses Ollama to classify
   which ones are AI tools. After the first scan completes (1–3 minutes
   depending on how many apps are installed), discovered tools appear in
   the coverage matrix.
3. Example discovered tools: GitHub Copilot, Cursor, Ollama, Devin, etc.

**Troubleshooting:** If discovery shows zero tools, check that:
- Ollama is running (`ollama list` should return models)
- The agent was started with `-ollama-model <model-you-have>` — the
  default `llama3.2:3b` may not be pulled; use `qwen3:8b` or `hermes3`

### Test 3 — Configure personnel and projects

1. Go to **Configuration** → **Personnel and projects**.
2. Add names to watch for (e.g., `Zainab Ahmed`, `Hassan Azwar`).
3. Add project codenames (e.g., `Geoint`, `Raven`).
4. These are the strings the system flags when detected in AI tool input.

### Test 4 — PII leakage detection (browser extension)

1. Ensure the browser extension is loaded and the capture token is set
   (see step 5 above).
2. Open ChatGPT, Claude, or Gemini in Chrome.
3. Type a message containing a name from your Personnel list, e.g.:
   > "Write a performance review for Zainab Ahmed on the Geoint project"
4. Press **Enter** or click the **Send** button.
5. Check the **PII Leakage Board** in the dashboard — the event should
   appear within seconds, showing the AI tool, severity, category, and
   the flagged text.

### Test 5 — PII leakage detection (API simulation)

You can also test without the browser extension by calling the agent's
capture API directly:

```bash
curl -X POST http://127.0.0.1:8734/capture \
  -H "Authorization: Bearer <local_capture_token from agent.json>" \
  -H "Content-Type: application/json" \
  -d '{"engine":"browser","ai_tool":"ChatGPT","text":"Draft a report for Hassan Azwar about the Raven project deadline."}'
```

A `{"flagged":true}` response means detection worked and the event is on
its way to the dashboard.

## Data persistence

All data persists across restarts — you do not start from scratch each time.

| Data | Storage | Survives restart? |
|---|---|---|
| Database (endpoints, events, personnel, discovery) | Docker volume `responsibleai_niftac_pgdata` | Yes |
| Agent enrollment and config | `agent/testrun/agent.json` | Yes |
| AI tool classification cache | `agent/testrun/classification_cache.json` | Yes — avoids re-classifying on restart |
| Gazetteer cache (offline fallback) | `agent/testrun/gazetteer_cache.json` | Yes |
| Unsent event queue | `agent/testrun/outbox.db` | Yes — retries on next start |
| Signing keys | Docker volume `responsibleai_niftac_signing_keys` | Yes |

**Important:** `docker compose stop` and `docker compose down` both
preserve data. Only `docker compose down -v` destroys the database
volume — do not use `-v` unless you want a clean slate.

## Running the tests

```bash
# Backend (needs a reachable Postgres/TimescaleDB — see backend/config.py)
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
backend/              FastAPI app — routers/, db_models.py, auth.py, signing.py, retention.py, bulletins.py
agent/                Go endpoint agent — discovery/, pii/, captureapi/, gazetteer/, transport/, config/
dashboard/            React + Vite SPA
browser-extension/    MV3 extension (Chromium + Firefox manifests)
db/schema.sql         Full schema — idempotent, safe to re-run against a live database
installer/agent.iss   Windows agent installer (Inno Setup)
deploy/               GPO/Intune fleet-rollout scripts and guide
.github/workflows/    CI
start.ps1             One-click startup script (PowerShell)
start.bat             Double-click launcher for start.ps1
docker-compose.yml    Production-shaped deployment
docker-compose.override.yml   Exposes API port 8000 for local development
Dockerfile            Multi-stage build (dashboard + backend)
Caddyfile             Reverse proxy config for production
```

## Dashboard pages

| Page | What it shows |
|---|---|
| **Endpoints** | Every machine running the agent — enrollment status, last heartbeat, agent version. Click an endpoint to see its discovery inventory and PII event history. |
| **PII Leakage Board** | Live feed of flagged events with severity, category, AI tool, and the flagged text. Filter by severity, category, or source. Export to CSV. |
| **System Discovery Board** | AI tools the agent found across the fleet, shown as a coverage matrix (tool vs. endpoint). |
| **Insights** | LLM-generated periodic bulletins summarizing detection trends (requires Ollama on the backend). |
| **Configuration** | Monitoring rules, personnel/project watchlists, structured ID patterns, departments, admin accounts, and audit log. |

## Endpoint health on the dashboard

Each endpoint's page shows whether monitoring is actually working there, and
the Endpoints list flags machines that need attention:

- **Browser coverage**: the extension checks in with the agent every 15
  minutes. Per browser you'll see *Working*, *No capture token* (deploy the
  token policy: `deploy/sync-local-capture-token.ps1`), *Token rejected* (the
  token belongs to another agent: re-run the sync), or *Not seen* (the
  browser is installed but the extension never checked in). Private-window
  access is shown too.
- **Local LLM**: *OK*, *Unreachable* or *Model not pulled*, with a count of
  prompts that couldn't get their Stage 2 check while it was down.
- **Reset enrollment**: a PC name can only enroll once. After reinstalling
  the agent or rebuilding a PC, click *Reset enrollment* on its page so it
  can enroll again.

The fleet installer (`installer/agent.iss`) installs Ollama beside the agent
and starts the agent with `-ollama-exe … -ollama-pull`: the agent runs
`ollama serve` itself as LocalSystem, and downloads its model on first start
(endpoints need access to the Ollama model registry once).

## Known limitations

- **AD / Azure AD / HRIS directory sync is not connected** — the schema
  and a manual entry path (dashboard → Configuration → Personnel &
  Projects) work today; live sync needs real directory credentials wired
  into a scheduled job.
- **Desktop AI tools are detected as installed, but typed content isn't
  captured** — only browser-based AI chat is covered by real text capture
  today. Desktop capture would require per-IDE plugins or
  TLS-interception infrastructure, neither of which is built yet.
- **Some installed apps may not appear in discovery** — the agent scans the
  Windows Uninstall registry keys (machine-wide, and per-user for every
  signed-in user) and the executables of running processes. MSIX/AppX
  (Microsoft Store) packages, and portable tools that aren't running during a
  scan, are not found.
- **mTLS is not implemented** — the system uses signed rotating bearer
  tokens instead (an intentional design choice).
