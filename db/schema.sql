-- AI Usage & Organizational Data Leakage Monitoring System
-- Schema per Backend Schema Document v1.0 — PostgreSQL + TimescaleDB.
--
-- Superseded the earlier single-admin/plain-Postgres schema (SRS v4 §5.1)
-- per explicit decision: full Super Admin + department-scoped Admin RBAC,
-- TimescaleDB hypertable for pii_events. This is a clean rewrite, not a
-- migration — no production data exists yet (pilot/test data only).

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS timescaledb;

-- ============================================================
-- ORGANIZATIONAL STRUCTURE
-- ============================================================

CREATE TABLE IF NOT EXISTS departments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT UNIQUE NOT NULL,
    description TEXT,                          -- feeds Stage 2 LLM prompt context
    alert_webhook_url TEXT,                    -- optional per-department alert channel (alerts.py)
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE departments ADD COLUMN IF NOT EXISTS alert_webhook_url TEXT;

-- ============================================================
-- AUTH & ROLES (created before endpoints/monitoring_config — both reference it)
-- ============================================================

CREATE TABLE IF NOT EXISTS admin_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,                -- bcrypt, never plaintext
    role TEXT NOT NULL CHECK (role IN ('super_admin', 'admin')),
    department_id UUID REFERENCES departments(id), -- NULL for super_admin
    can_configure BOOLEAN NOT NULL DEFAULT true,
    must_change_password BOOLEAN NOT NULL DEFAULT true,
    created_by UUID REFERENCES admin_users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login TIMESTAMPTZ,
    CONSTRAINT admin_dept_check CHECK (
        (role = 'super_admin' AND department_id IS NULL) OR
        (role = 'admin' AND department_id IS NOT NULL)
    )
);

-- ============================================================
-- ENDPOINTS & DISCOVERY
-- ============================================================

CREATE TABLE IF NOT EXISTS endpoints (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pc_name TEXT UNIQUE NOT NULL,
    os TEXT NOT NULL CHECK (os IN ('windows', 'macos', 'ubuntu')),
    department_id UUID REFERENCES departments(id),
    logged_in_user TEXT,                        -- identity key for person-level config resolution
    agent_token_hash TEXT,                       -- bearer token, hashed, never stored plaintext; NULL = enrollment reset by an admin
    agent_version TEXT,
    last_heartbeat TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_endpoints_department ON endpoints(department_id);
-- Added after the initial schema (enrollment reset): safe to re-run.
ALTER TABLE endpoints ALTER COLUMN agent_token_hash DROP NOT NULL;
-- Local LLM health reported on each heartbeat (Stage 2 and discovery depend on it).
ALTER TABLE endpoints ADD COLUMN IF NOT EXISTS llm_status TEXT;
ALTER TABLE endpoints ADD COLUMN IF NOT EXISTS llm_error TEXT;
ALTER TABLE endpoints ADD COLUMN IF NOT EXISTS llm_checked_at TIMESTAMPTZ;
ALTER TABLE endpoints ADD COLUMN IF NOT EXISTS stage2_failures_total INTEGER NOT NULL DEFAULT 0;

-- Self-building AI product catalog: fingerprint (binary hash or domain) is
-- classified once by evidence, then reused fleet-wide — no static product list.
CREATE TABLE IF NOT EXISTS ai_product_catalog (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    fingerprint TEXT UNIQUE NOT NULL,
    fingerprint_type TEXT NOT NULL CHECK (fingerprint_type IN ('binary_hash', 'domain')),
    product_name_guess TEXT,
    category TEXT,                               -- 'chatbot' | 'coding-assistant' | 'local-model-runtime' | 'other'
    is_ai_product BOOLEAN NOT NULL,
    confidence TEXT CHECK (confidence IN ('high', 'medium', 'low')),
    classified_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    admin_reviewed BOOLEAN NOT NULL DEFAULT false,
    admin_override BOOLEAN                        -- null = no override
);

CREATE TABLE IF NOT EXISTS endpoint_inventory (
    endpoint_id UUID NOT NULL REFERENCES endpoints(id) ON DELETE CASCADE,
    catalog_id UUID NOT NULL REFERENCES ai_product_catalog(id),
    first_seen TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen TIMESTAMPTZ NOT NULL DEFAULT now(),
    detection_source TEXT NOT NULL CHECK (detection_source IN ('local_agent', 'browser_extension')),
    PRIMARY KEY (endpoint_id, catalog_id)
);

CREATE TABLE IF NOT EXISTS browser_coverage (
    endpoint_id UUID NOT NULL REFERENCES endpoints(id) ON DELETE CASCADE,
    browser_name TEXT NOT NULL,
    coverage_state TEXT NOT NULL,                 -- see browser_coverage_coverage_state_check below
    private_mode_gap BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (endpoint_id, browser_name)
);
-- Coverage states reported by the agent from extension pings (added after
-- the initial schema; the original three values stay valid). Re-runnable.
ALTER TABLE browser_coverage DROP CONSTRAINT IF EXISTS browser_coverage_coverage_state_check;
ALTER TABLE browser_coverage ADD CONSTRAINT browser_coverage_coverage_state_check CHECK (coverage_state IN (
    'active', 'no_token', 'token_rejected', 'not_seen', 'full', 'partial_fallback', 'unclassified'));
ALTER TABLE browser_coverage ADD COLUMN IF NOT EXISTS extension_version TEXT;
ALTER TABLE browser_coverage ADD COLUMN IF NOT EXISTS last_seen TIMESTAMPTZ;

-- ============================================================
-- PII / SENSITIVE-DATA EVENTS (TimescaleDB hypertable)
-- ============================================================

CREATE TABLE IF NOT EXISTS pii_events (
    id UUID DEFAULT gen_random_uuid(),
    endpoint_id UUID REFERENCES endpoints(id),
    department_id UUID REFERENCES departments(id),   -- denormalized at write time for fast scoped filtering
    catalog_id UUID REFERENCES ai_product_catalog(id),
    source TEXT NOT NULL CHECK (source IN ('local_agent', 'browser_extension')),
    category TEXT NOT NULL CHECK (category IN ('personnel_name', 'project_name', 'department', 'structured_id', 'semantic')),
    flagged_snippet TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('medium', 'high', 'critical')),
    detection_stage TEXT NOT NULL CHECK (detection_stage IN ('stage1', 'stage2')),
    confidence TEXT,
    ai_tool TEXT,                                     -- tool name reported by the capture source (e.g. "ChatGPT")
    "timestamp" TIMESTAMPTZ NOT NULL DEFAULT now(),
    reviewed BOOLEAN NOT NULL DEFAULT false,
    false_positive BOOLEAN,
    explanation_context TEXT,
    explanation_intent TEXT,
    explanation_sentiment TEXT CHECK (explanation_sentiment IN ('neutral', 'curious', 'concerned', 'urgent', 'negative')),
    explanation_generated_at TIMESTAMPTZ,
    PRIMARY KEY (id, "timestamp")                     -- hypertable partition column must be in the key
);
SELECT create_hypertable('pii_events', 'timestamp', if_not_exists => TRUE);
-- Added after the initial schema: keeps re-running this file safe against a
-- database created before the column existed.
ALTER TABLE pii_events ADD COLUMN IF NOT EXISTS ai_tool TEXT;
CREATE INDEX IF NOT EXISTS idx_pii_events_department ON pii_events(department_id, "timestamp" DESC);
CREATE INDEX IF NOT EXISTS idx_pii_events_severity ON pii_events(severity, "timestamp" DESC);

-- ============================================================
-- GAZETTEERS (synced from AD/HRIS, manual fallback supported)
-- ============================================================

CREATE TABLE IF NOT EXISTS gazetteer_personnel (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    full_name TEXT NOT NULL,
    department_id UUID REFERENCES departments(id),
    source TEXT NOT NULL CHECK (source IN ('ad_sync', 'hris_sync', 'manual')),
    synced_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    active BOOLEAN NOT NULL DEFAULT true
);
CREATE INDEX IF NOT EXISTS idx_gazetteer_personnel_name ON gazetteer_personnel(full_name);

CREATE TABLE IF NOT EXISTS gazetteer_projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_name TEXT NOT NULL,
    codenames TEXT[],
    department_id UUID REFERENCES departments(id),
    source TEXT NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- TRD §3.1: org-specific structured ID formats (e.g. a CNIC-style
-- XXXXX-XXXXXXX-X pattern), configurable during setup rather than
-- hardcoded — Stage 1's deterministic regex-match category, alongside the
-- personnel/project/department gazetteer matches above.
CREATE TABLE IF NOT EXISTS structured_id_patterns (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    label TEXT NOT NULL,                       -- e.g. "CNIC", "Employee ID"
    pattern TEXT NOT NULL,                     -- regex, matched by the agent locally
    department_id UUID REFERENCES departments(id),  -- NULL = organization-wide
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============================================================
-- MONITORING CONFIGURATION (department-wide or per-person)
-- ============================================================

CREATE TABLE IF NOT EXISTS monitoring_config (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    scope_type TEXT NOT NULL CHECK (scope_type IN ('department', 'user')),
    scope_id TEXT NOT NULL,                       -- department_id OR logged_in_user identity
    web_extension_enabled BOOLEAN NOT NULL DEFAULT true,
    desktop_discovery_enabled BOOLEAN NOT NULL DEFAULT true,
    desktop_pii_monitoring_enabled BOOLEAN NOT NULL DEFAULT true,
    set_by UUID REFERENCES admin_users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (scope_type, scope_id)
);

CREATE TABLE IF NOT EXISTS config_audit_log (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    changed_by UUID REFERENCES admin_users(id),
    scope_type TEXT NOT NULL,
    scope_id TEXT NOT NULL,
    field_changed TEXT NOT NULL,
    old_value TEXT,
    new_value TEXT,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ============================================================
-- INSIGHTS
-- ============================================================

CREATE TABLE IF NOT EXISTS insight_bulletins (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id UUID REFERENCES departments(id), -- NULL = global/fleet-wide bulletin
    generated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    summary_text TEXT NOT NULL,
    period_start TIMESTAMPTZ,
    period_end TIMESTAMPTZ
);
