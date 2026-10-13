import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import {
  assignEndpointDepartment,
  explainPiiEvent,
  getDepartments,
  getEndpointDetail,
  isSuperAdmin,
  resetEndpointEnrollment,
} from "../lib/api";

const OS_LABEL = { windows: "Windows", macos: "macOS", ubuntu: "Ubuntu" };

// Browser coverage states reported by the agent from extension check-ins.
const COVERAGE = {
  active: { label: "Working", note: "Checking in with a valid capture token" },
  no_token: { label: "No capture token", note: "Installed, but can't send prompts to the agent: deploy the token policy" },
  token_rejected: { label: "Token rejected", note: "Its token doesn't match this PC's agent: re-run the token sync" },
  not_seen: { label: "Not seen", note: "Browser installed, but the extension hasn't checked in: missing or disabled" },
  full: { label: "Full", note: "" },
  partial_fallback: { label: "Partial", note: "" },
  unclassified: { label: "Unclassified", note: "" },
};

const LLM_LABEL = { ok: "OK", unreachable: "Unreachable", model_missing: "Model not pulled" };

function formatDate(iso) {
  return new Date(iso).toLocaleDateString("en-GB", { day: "2-digit", month: "short", year: "numeric" });
}

function formatDateTime(iso) {
  const d = new Date(iso);
  return `${formatDate(iso)}, ${d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" })}`;
}

function formatTime(iso) {
  return new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function EventRow({ event }) {
  const [expanded, setExpanded] = useState(false);
  const [explanation, setExplanation] = useState(
    event.explanation_context
      ? { context: event.explanation_context, intent: event.explanation_intent, sentiment: event.explanation_sentiment }
      : null,
  );
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(null);

  async function handleExplain() {
    if (explanation) {
      setExpanded((v) => !v);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const result = await explainPiiEvent(event.id);
      setExplanation(result);
      setExpanded(true);
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }

  return (
    <>
      <tr>
        <td>
          <span className="time-main">{formatTime(event.timestamp)}</span>
          <span className="time-date">{formatDate(event.timestamp)}</span>
        </td>
        <td>
          <span className="src-cell">{event.source}</span>
        </td>
        <td>{event.ai_tool || <span className="muted">Not identified</span>}</td>
        <td>
          <span className="cat-cell">
            <span className="cat-dash">—</span>
            {event.category}
          </span>
        </td>
        <td>
          <span className={`sev sev-${event.severity}`}>{event.severity}</span>
        </td>
        <td className="snippet">{event.flagged_snippet}</td>
        <td className="col-actions">
          <button className="explain-btn" onClick={handleExplain} disabled={loading}>
            {loading ? "Explaining…" : explanation ? (expanded ? "Hide" : "Explain") : "Explain"}
          </button>
        </td>
      </tr>

      {expanded && explanation && (
        <tr>
          <td colSpan={7} className="explain-panel">
            <p>
              <span className="explain-key">Context</span>
              {explanation.context}
            </p>
            <p>
              <span className="explain-key">Possible intent</span>
              {explanation.intent}
            </p>
            <p>
              <span className="explain-key">Sentiment</span>
              {explanation.sentiment}
            </p>
            <p className="explain-caveat">
              AI-generated interpretation, not a verified fact — treat as a hint for triage, not a conclusion.
            </p>
          </td>
        </tr>
      )}

      {error && (
        <tr>
          <td colSpan={7}>
            <p className="error-msg" style={{ margin: 0 }}>
              {error}
            </p>
          </td>
        </tr>
      )}
    </>
  );
}

export default function ProfileDetail() {
  const { id } = useParams();
  const [profile, setProfile] = useState(null);
  const [departments, setDepartments] = useState([]);
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(true);
  const [pendingDept, setPendingDept] = useState("");
  const [saving, setSaving] = useState(false);
  const [confirmingReset, setConfirmingReset] = useState(false);
  const [resetting, setResetting] = useState(false);
  const [severityFilter, setSeverityFilter] = useState("all");

  function refresh() {
    getEndpointDetail(id)
      .then((p) => {
        setProfile(p);
        setPendingDept(p.department_id || "");
      })
      .catch((err) => setError(err.message))
      .finally(() => setLoading(false));
  }

  useEffect(refresh, [id]);
  useEffect(() => {
    if (isSuperAdmin()) getDepartments().then(setDepartments).catch(() => {});
  }, []);

  // Memoized off `profile` itself — a bare `?? []` fallback allocates a fresh
  // array every render and silently defeats every useMemo below it.
  const events = useMemo(() => profile?.pii_events ?? [], [profile]);
  const tools = useMemo(() => profile?.discovered_tools ?? [], [profile]);
  const coverage = useMemo(() => profile?.browser_coverage ?? [], [profile]);

  const counts = useMemo(
    () => ({
      all: events.length,
      critical: events.filter((e) => e.severity === "critical").length,
      high: events.filter((e) => e.severity === "high").length,
      medium: events.filter((e) => e.severity === "medium").length,
    }),
    [events],
  );

  // Earliest discovery sighting doubles as "first seen" for the endpoint —
  // enrollment itself is not timestamped on the profile payload.
  const firstSeen = useMemo(() => {
    const stamps = tools.map((t) => new Date(t.first_seen).getTime()).filter(Number.isFinite);
    return stamps.length ? new Date(Math.min(...stamps)).toISOString() : null;
  }, [tools]);

  const visibleEvents = useMemo(
    () => (severityFilter === "all" ? events : events.filter((e) => e.severity === severityFilter)),
    [events, severityFilter],
  );

  async function handleSaveAssignment() {
    setSaving(true);
    setError(null);
    try {
      await assignEndpointDepartment(id, pendingDept);
      refresh();
    } catch (err) {
      setError(err.message);
    } finally {
      setSaving(false);
    }
  }

  async function handleResetEnrollment() {
    setResetting(true);
    setError(null);
    try {
      await resetEndpointEnrollment(id);
      setConfirmingReset(false);
      refresh();
    } catch (err) {
      setError(err.message);
    } finally {
      setResetting(false);
    }
  }

  if (loading) return <p className="state-msg">Loading…</p>;
  if (error && !profile) return <p className="error-msg">{error}</p>;
  if (!profile) return null;

  // The API takes a required UUID, so "Unassigned" is a display state only —
  // there is no way to clear an assignment once made.
  const dirty = pendingDept !== (profile.department_id || "");
  const canSave = isSuperAdmin() && dirty && pendingDept !== "";
  const SEV_FILTERS = [
    { key: "all", label: "All", count: counts.all },
    { key: "critical", label: "Critical", count: counts.critical },
    { key: "high", label: "High", count: counts.high },
    { key: "medium", label: "Medium", count: counts.medium },
  ];

  return (
    <div>
      <nav className="breadcrumb">
        <Link to="/" className="crumb-link">
          <span aria-hidden="true">‹</span> Endpoints
        </Link>
        <span className="crumb-sep">/</span>
        <span className="crumb-current">{profile.pc_name}</span>
      </nav>

      <header className="head">
        <div>
          <p className="eyebrow">Endpoint detail</p>
          <h1 className="detail-h1">{profile.pc_name}</h1>
          <p className="meta-line">
            <span>{OS_LABEL[profile.os] ?? profile.os}</span>
            <span className="meta-dot">·</span>
            <span>
              Agent <span className="mono">{profile.agent_version ?? "unknown"}</span>
            </span>
            <span className="meta-dot">·</span>
            <span>
              Last heartbeat{" "}
              <span className="mono">
                {profile.last_heartbeat ? formatDateTime(profile.last_heartbeat) : "never"}
              </span>
            </span>
            <span className="meta-dot">·</span>
            <span>
              Local LLM <span className="mono">{LLM_LABEL[profile.llm_status] ?? "not reported"}</span>
            </span>
          </p>
          {profile.llm_status && profile.llm_status !== "ok" && (
            <p className="notice-warn">
              This PC's local LLM is {LLM_LABEL[profile.llm_status].toLowerCase()}
              {profile.llm_error ? ` (${profile.llm_error})` : ""}. Typos in names and topic-only leaks need it, so
              they go undetected here until it's fixed.
              {profile.stage2_failures_total > 0 &&
                ` ${profile.stage2_failures_total} prompt${profile.stage2_failures_total === 1 ? " was" : "s were"} not fully checked.`}
            </p>
          )}
        </div>

        <div className="figures">
          <div className="figure">
            <p className="figure-label">AI tools found</p>
            <span className="figure-value">{tools.length}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Findings</p>
            <span className="figure-value">{counts.all}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Critical</p>
            <span className="figure-value">{counts.critical}</span>
            <span className="figure-unit">of {counts.all}</span>
          </div>
          <div className="figure">
            <p className="figure-label">First seen</p>
            <span className="figure-value" style={{ fontSize: 19 }}>
              {firstSeen ? formatDate(firstSeen) : "—"}
            </span>
          </div>
        </div>
      </header>

      <section className="panel">
        <div className="panel-group">
          <span className="inline-label">Department</span>
          <select
            className="select"
            value={pendingDept}
            onChange={(e) => setPendingDept(e.target.value)}
            disabled={!isSuperAdmin()}
          >
            <option value="">Unassigned</option>
            {departments.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}
              </option>
            ))}
          </select>

          <span className="panel-rule" />

          <span className="inline-label">Effective config</span>
          <span className="config-source">{profile.effective_config?.source}</span>
        </div>

        <div className="btn-row">
          {profile.enrollment_reset ? (
            <span className="config-source">Enrollment reset · waiting for the agent to enroll again</span>
          ) : confirmingReset ? (
            <>
              <span className="config-source">Revoke this PC's agent token?</span>
              <button className="btn-sm btn-outline" onClick={() => setConfirmingReset(false)} disabled={resetting}>
                Keep
              </button>
              <button className="btn-sm btn-solid" onClick={handleResetEnrollment} disabled={resetting}>
                {resetting ? "Resetting…" : "Reset enrollment"}
              </button>
            </>
          ) : (
            <button
              className="btn-sm btn-outline"
              onClick={() => setConfirmingReset(true)}
              title="Revokes the agent's token so this PC, after a reinstall or rebuild, can enroll again"
            >
              Reset enrollment
            </button>
          )}
          <button
            className="btn-sm btn-solid"
            onClick={handleSaveAssignment}
            disabled={!canSave || saving}
            title={dirty && pendingDept === "" ? "The API cannot clear an assignment — pick a department" : undefined}
          >
            {saving ? "Saving…" : "Save assignment"}
          </button>
        </div>
      </section>

      {error && (
        <p className="error-msg" style={{ marginTop: 16 }}>
          {error}
        </p>
      )}

      <section className="section">
        <div className="section-head">
          <h2 className="section-title">Browser coverage</h2>
        </div>

        <div className="board">
          {coverage.length === 0 ? (
            <p className="state-msg">No browser reports yet. The agent sends them on each scan.</p>
          ) : (
            <>
              <div className="board-scroll">
                <table className="data-grid">
                  <thead>
                    <tr>
                      <th>Browser</th>
                      <th>Extension</th>
                      <th>Version</th>
                      <th>Private windows</th>
                      <th>Last check-in</th>
                    </tr>
                  </thead>
                  <tbody>
                    {coverage.map((c) => {
                      const state = COVERAGE[c.coverage_state] ?? { label: c.coverage_state, note: "" };
                      return (
                        <tr key={c.browser_name}>
                          <td>{c.browser_name}</td>
                          <td>
                            <span className={`chip${c.coverage_state === "active" ? "" : " chip-warn"}`} title={state.note}>
                              {state.label}
                            </span>
                          </td>
                          <td>{c.extension_version ? <span className="mono">{c.extension_version}</span> : <span className="muted">—</span>}</td>
                          <td>{c.private_mode_gap ? "Not monitored" : <span className="muted">Monitored or unknown</span>}</td>
                          <td>
                            {c.last_seen ? (
                              <span className="stamp">{formatDateTime(c.last_seen)}</span>
                            ) : (
                              <span className="muted">Never</span>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              <div className="board-foot">
                <span>
                  {coverage.filter((c) => c.coverage_state !== "active").length} of {coverage.length} need attention
                </span>
                <span>The extension checks in every 15 min</span>
              </div>
            </>
          )}
        </div>
      </section>

      <section className="section">
        <div className="section-head">
          <h2 className="section-title">Discovery inventory</h2>
        </div>

        <div className="board">
          {tools.length === 0 ? (
            <p className="state-msg">No AI tools discovered yet</p>
          ) : (
            <>
              <div className="board-scroll">
                <table className="data-grid">
                  <thead>
                    <tr>
                      <th>Tool</th>
                      <th>Category</th>
                      <th>Source</th>
                      <th>Last seen</th>
                    </tr>
                  </thead>
                  <tbody>
                    {tools.map((t) => (
                      <tr key={`${t.tool_name}-${t.source}`}>
                        <td>{t.tool_name}</td>
                        <td>
                          {t.tool_category ? (
                            <span className="cat-cell">
                              <span className="cat-dash">—</span>
                              {t.tool_category}
                            </span>
                          ) : (
                            <span className="muted">—</span>
                          )}
                        </td>
                        <td>
                          <span className="src-cell">{t.source}</span>
                        </td>
                        <td>
                          <span className="stamp">{formatDateTime(t.last_seen)}</span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div className="board-foot">
                <span>
                  {tools.length} {tools.length === 1 ? "tool" : "tools"}
                </span>
                <span>Scan every 20 min by default</span>
              </div>
            </>
          )}
        </div>
      </section>

      <section className="section">
        <div className="section-head">
          <h2 className="section-title">PII leakage history</h2>
          <div className="filters">
            {SEV_FILTERS.map((f) => (
              <button
                key={f.key}
                type="button"
                onClick={() => setSeverityFilter(f.key)}
                className={`filter${severityFilter === f.key ? " is-active" : ""}`}
              >
                {f.label}
                <span className="filter-count">{f.count}</span>
              </button>
            ))}
          </div>
        </div>

        <div className="board">
          {visibleEvents.length === 0 ? (
            <p className="state-msg">
              {events.length === 0 ? "No flagged events for this endpoint" : "No events at this severity"}
            </p>
          ) : (
            <>
              <div className="board-scroll">
                <table className="data-grid">
                  <thead>
                    <tr>
                      <th>Time</th>
                      <th>Source</th>
                      <th>AI tool</th>
                      <th>Category</th>
                      <th>Severity</th>
                      <th>Flagged snippet</th>
                      <th className="col-actions">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {visibleEvents.map((event) => (
                      <EventRow key={event.id} event={event} />
                    ))}
                  </tbody>
                </table>
              </div>
              <div className="board-foot">
                <span>
                  Showing {visibleEvents.length} of {events.length}
                </span>
                <span>Full snippets kept 90 days</span>
              </div>
            </>
          )}
        </div>
      </section>
    </div>
  );
}
