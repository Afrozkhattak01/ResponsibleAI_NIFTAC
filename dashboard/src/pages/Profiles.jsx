import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { getEndpoints } from "../lib/api";

const OS_LABEL = { windows: "Windows", macos: "macOS", ubuntu: "Ubuntu" };

function formatStamp(iso) {
  const d = new Date(iso);
  const date = d.toLocaleDateString("en-GB", { day: "2-digit", month: "short", year: "numeric" });
  const time = d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
  return `${date}, ${time}`;
}

// "Today" / "Yesterday" / "N days ago" — calendar-day difference, so an event
// at 23:50 last night reads "Yesterday" rather than "0 days ago".
function relativeDay(iso) {
  const then = new Date(iso);
  const startOfToday = new Date();
  startOfToday.setHours(0, 0, 0, 0);
  const startOfThen = new Date(then);
  startOfThen.setHours(0, 0, 0, 0);
  const days = Math.round((startOfToday - startOfThen) / 86_400_000);
  if (days <= 0) return "Today";
  if (days === 1) return "Yesterday";
  return `${days} days ago`;
}

export default function Profiles() {
  const [endpoints, setEndpoints] = useState([]);
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState("all");
  const [query, setQuery] = useState("");
  const navigate = useNavigate();

  useEffect(() => {
    getEndpoints()
      .then(setEndpoints)
      .catch((err) => setError(err.message))
      .finally(() => setLoading(false));
  }, []);

  const reporting = useMemo(() => endpoints.filter((e) => e.last_heartbeat), [endpoints]);
  const awaiting = useMemo(() => endpoints.filter((e) => !e.last_heartbeat), [endpoints]);

  // "Agent build" counts distinct versions actually reporting in, so a fleet
  // mid-rollout shows 2 and an admin can spot the split without opening rows.
  const buildCount = useMemo(
    () => new Set(endpoints.map((e) => e.agent_version).filter(Boolean)).size,
    [endpoints],
  );

  const rows = useMemo(() => {
    const base = filter === "reporting" ? reporting : filter === "awaiting" ? awaiting : endpoints;
    const q = query.trim().toLowerCase();
    if (!q) return base;
    return base.filter((e) =>
      [e.pc_name, e.logged_in_user, e.agent_version, OS_LABEL[e.os] ?? e.os]
        .filter(Boolean)
        .some((v) => String(v).toLowerCase().includes(q)),
    );
  }, [filter, query, endpoints, reporting, awaiting]);

  const FILTERS = [
    { key: "all", label: "All", count: endpoints.length },
    { key: "reporting", label: "Reporting", count: reporting.length },
    { key: "awaiting", label: "Awaiting", count: awaiting.length },
  ];

  return (
    <div>
      <header className="head">
        <div>
          <p className="eyebrow">Agent fleet</p>
          <h1 className="h1">Endpoints</h1>
          <p className="subline">Every machine running the monitoring agent, and when each one last reported in.</p>
        </div>

        <div className="figures">
          <div className="figure">
            <p className="figure-label">Registered</p>
            <span className="figure-value">{endpoints.length}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Reporting</p>
            <span className="figure-value">{reporting.length}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Awaiting</p>
            <span className="figure-value">{awaiting.length}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Agent build</p>
            <span className="figure-value">{buildCount}</span>
            <span className="figure-unit">{buildCount === 1 ? "version" : "versions"}</span>
          </div>
        </div>
      </header>

      <div className="controls">
        <div className="filters">
          {FILTERS.map((f) => (
            <button
              key={f.key}
              type="button"
              onClick={() => setFilter(f.key)}
              className={`filter${filter === f.key ? " is-active" : ""}`}
            >
              {f.label}
              <span className="filter-count">{f.count}</span>
            </button>
          ))}
        </div>

        <div className="search">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="11" cy="11" r="7" stroke="currentColor" strokeWidth="2" />
            <path d="m20 20-3.5-3.5" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search endpoints"
            aria-label="Search endpoints"
          />
        </div>
      </div>

      {error && <p className="error-msg">{error}</p>}

      <section className="board">
        {loading ? (
          <p className="state-msg">Loading…</p>
        ) : rows.length === 0 ? (
          <p className="state-msg">
            {endpoints.length === 0 ? "No endpoints have checked in yet" : "No endpoints match this view"}
          </p>
        ) : (
          <>
            <div className="board-scroll">
              <table className="data-grid">
                <thead>
                  <tr>
                    <th>Endpoint</th>
                    <th>User</th>
                    <th>Agent</th>
                    <th>
                      Last heartbeat
                      <span className="sort-caret">▾</span>
                    </th>
                    <th>State</th>
                    <th className="col-actions">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((row) => {
                    const live = Boolean(row.last_heartbeat);
                    return (
                      <tr
                        key={row.id}
                        className="is-clickable"
                        onClick={() => navigate(`/profiles/${row.id}`)}
                      >
                        <td>
                          <div className="endpoint-cell">
                            <span className={`status-dot ${live ? "is-live" : "is-idle"}`} />
                            <span>
                              <span className="hostname">{row.pc_name}</span>
                              <span className="os-line">{OS_LABEL[row.os] ?? row.os}</span>
                            </span>
                          </div>
                        </td>
                        <td>{row.logged_in_user || <span className="muted">Not reported</span>}</td>
                        <td>
                          {row.agent_version ? (
                            <span className="version-chip">{row.agent_version}</span>
                          ) : (
                            <span className="muted">None</span>
                          )}
                        </td>
                        <td>
                          {live ? (
                            <>
                              <span className="stamp">{formatStamp(row.last_heartbeat)}</span>
                              <span className="stamp-rel">{relativeDay(row.last_heartbeat)}</span>
                            </>
                          ) : (
                            <>
                              <span className="stamp">Never</span>
                              <span className="stamp-rel">No agent data yet</span>
                            </>
                          )}
                        </td>
                        <td>
                          <span className="chip-row">
                            <span className="chip">{live ? "Reporting" : "Awaiting"}</span>
                            {row.coverage_issues > 0 && (
                              <span className="chip chip-warn" title="A browser's extension isn't checking in with a working token">
                                Extension ×{row.coverage_issues}
                              </span>
                            )}
                            {row.llm_status && row.llm_status !== "ok" && (
                              <span className="chip chip-warn" title={row.llm_error || "Local LLM not working"}>
                                {row.llm_status === "model_missing" ? "Model missing" : "LLM down"}
                              </span>
                            )}
                          </span>
                        </td>
                        <td className="col-actions">
                          <button
                            type="button"
                            className="row-menu"
                            aria-label={`Open ${row.pc_name}`}
                            onClick={(e) => {
                              e.stopPropagation();
                              navigate(`/profiles/${row.id}`);
                            }}
                          >
                            …
                          </button>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            <div className="board-foot">
              <span>
                Showing {rows.length} of {endpoints.length}
              </span>
              <span>Heartbeat every 20 min by default</span>
            </div>
          </>
        )}
      </section>
    </div>
  );
}
