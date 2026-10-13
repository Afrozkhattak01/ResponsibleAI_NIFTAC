import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { downloadPiiEventsCsv, getPiiEvents, getPiiTrends, getWebSocketUrl, reviewPiiEvent } from "../lib/api";
import TrendChart from "../components/TrendChart";

const TREND_DAYS = 14;

function formatTime(iso) {
  return new Date(iso).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

// MM-DD keeps the second line narrow — the year is redundant on a 14-day board.
function formatShortDate(iso) {
  const d = new Date(iso);
  return `${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function eventMatchesFilters(event, filters) {
  if (filters.severity && event.severity !== filters.severity) return false;
  if (filters.category && event.category !== filters.category) return false;
  if (filters.source && event.source !== filters.source) return false;
  return true;
}

export default function PiiBoard() {
  const [events, setEvents] = useState([]);
  const [filters, setFilters] = useState({ severity: "", category: "", source: "" });
  const [query, setQuery] = useState("");
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(true);
  const [trends, setTrends] = useState(null);
  const [trendMode, setTrendMode] = useState("severity");
  const [live, setLive] = useState(false);
  const [exporting, setExporting] = useState(false);
  const filtersRef = useRef(filters);
  filtersRef.current = filters;

  useEffect(() => {
    setLoading(true);
    const activeFilters = Object.fromEntries(Object.entries(filters).filter(([, v]) => v));
    getPiiEvents(activeFilters)
      .then(setEvents)
      .catch((err) => setError(err.message))
      .finally(() => setLoading(false));
  }, [filters]);

  useEffect(() => {
    getPiiTrends(TREND_DAYS).then(setTrends).catch(() => {});
  }, []);

  // Live push (FR4.2): new flagged events stream in over WebSocket instead
  // of only appearing after a manual refresh.
  useEffect(() => {
    let socket;
    let reconnectTimer;
    let cancelled = false;

    function connect() {
      socket = new WebSocket(getWebSocketUrl("/ws/pii-events"));

      socket.onopen = () => setLive(true);
      socket.onclose = () => {
        setLive(false);
        if (!cancelled) reconnectTimer = setTimeout(connect, 3000);
      };
      socket.onerror = () => socket.close();
      socket.onmessage = (msg) => {
        const event = JSON.parse(msg.data);
        if (eventMatchesFilters(event, filtersRef.current)) {
          setEvents((prev) => [event, ...prev]);
        }
      };
    }

    connect();
    return () => {
      cancelled = true;
      clearTimeout(reconnectTimer);
      socket?.close();
    };
  }, []);

  function updateFilter(key, value) {
    setFilters((prev) => ({ ...prev, [key]: value }));
  }

  async function toggleFalsePositive(event) {
    try {
      const updated = await reviewPiiEvent(event.id, { reviewed: true, false_positive: !event.false_positive });
      setEvents((prev) => prev.map((e) => (e.id === updated.id ? updated : e)));
    } catch (err) {
      setError(err.message);
    }
  }

  async function handleExport() {
    setExporting(true);
    try {
      await downloadPiiEventsCsv();
    } catch (err) {
      setError(err.message);
    } finally {
      setExporting(false);
    }
  }

  // Server handles the dropdowns; the text box narrows that result set further
  // without a round trip, so typing stays responsive.
  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return events;
    return events.filter((e) =>
      [e.flagged_snippet, e.pc_name, e.ai_tool, e.category, e.source]
        .filter(Boolean)
        .some((v) => String(v).toLowerCase().includes(q)),
    );
  }, [events, query]);

  const trendTotal = useMemo(() => {
    if (!trends) return 0;
    const series = trendMode === "category" ? trends.by_category : trends.by_severity;
    return Object.values(series)
      .flat()
      .reduce((a, b) => a + b, 0);
  }, [trends, trendMode]);

  return (
    <div>
      <header className="title-row">
        <div>
          <p className="eyebrow">Detections</p>
          <div className="title-live">
            <h1 className="h1">PII leakage board</h1>
            <span className="live">
              <span className={`live-dot${live ? "" : " is-off"}`} />
              {live ? "Live" : "Reconnecting…"}
            </span>
          </div>
        </div>
        <button onClick={handleExport} disabled={exporting} className="btn-sm btn-outline">
          {exporting ? "Exporting…" : "Export CSV"}
        </button>
      </header>

      <section className="card">
        <div className="card-head">
          <div className="card-title">
            <h2>Detection trend</h2>
            <span className="eyebrow" style={{ margin: 0 }}>
              Last {TREND_DAYS} days
            </span>
          </div>
          <div className="filters">
            <button
              type="button"
              className={`filter${trendMode === "severity" ? " is-active" : ""}`}
              onClick={() => setTrendMode("severity")}
            >
              By severity
            </button>
            <button
              type="button"
              className={`filter${trendMode === "category" ? " is-active" : ""}`}
              onClick={() => setTrendMode("category")}
            >
              By category
            </button>
          </div>
        </div>

        <div className="card-body">
          <TrendChart trends={trends} mode={trendMode} />
        </div>

        <div className="board-foot">
          <span>
            {trendTotal} {trendTotal === 1 ? "detection" : "detections"} across {TREND_DAYS} days
          </span>
          <span>Bands stack to the daily total</span>
        </div>
      </section>

      <div className="filter-bar">
        <div className="select-row">
          <select
            className="select select-inline"
            value={filters.severity}
            onChange={(e) => updateFilter("severity", e.target.value)}
            aria-label="Filter by severity"
          >
            <option value="">All severities</option>
            <option value="critical">Critical</option>
            <option value="high">High</option>
            <option value="medium">Medium</option>
          </select>
          <select
            className="select select-inline"
            value={filters.category}
            onChange={(e) => updateFilter("category", e.target.value)}
            aria-label="Filter by category"
          >
            <option value="">All categories</option>
            <option value="personnel_name">Personnel</option>
            <option value="project_name">Project</option>
            <option value="department">Department</option>
            <option value="structured_id">Structured ID</option>
            <option value="semantic">Semantic</option>
          </select>
          <select
            className="select select-inline"
            value={filters.source}
            onChange={(e) => updateFilter("source", e.target.value)}
            aria-label="Filter by source"
          >
            <option value="">All sources</option>
            <option value="browser_extension">Browser Extension</option>
            <option value="local_agent">Local Agent</option>
          </select>
        </div>

        <div className="search search-wide">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle cx="11" cy="11" r="7" stroke="currentColor" strokeWidth="2" />
            <path d="m20 20-3.5-3.5" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
          </svg>
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search snippets and machines"
            aria-label="Search snippets and machines"
          />
        </div>
      </div>

      {error && <p className="error-msg">{error}</p>}

      <section className="board">
        {loading ? (
          <p className="state-msg">Loading…</p>
        ) : rows.length === 0 ? (
          <p className="state-msg">{events.length === 0 ? "No flagged events yet" : "No events match this view"}</p>
        ) : (
          <>
            <div className="board-scroll">
              <table className="data-grid">
                <thead>
                  <tr>
                    <th>Time</th>
                    <th>PC</th>
                    <th>Source</th>
                    <th>AI tool</th>
                    <th>Category</th>
                    <th>Severity</th>
                    <th>Flagged snippet</th>
                    <th className="col-actions">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((event) => (
                    <tr key={event.id}>
                      <td>
                        <span className="time-main">{formatTime(event.timestamp)}</span>
                        <span className="time-date">{formatShortDate(event.timestamp)}</span>
                      </td>
                      <td>
                        {event.endpoint_id ? (
                          <Link className="pc-link" to={`/profiles/${event.endpoint_id}`}>
                            {event.pc_name}
                          </Link>
                        ) : (
                          <span className="hostname">{event.pc_name || "—"}</span>
                        )}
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
                        <button
                          className="explain-btn"
                          onClick={(e) => {
                            e.stopPropagation();
                            toggleFalsePositive(event);
                          }}
                        >
                          {event.false_positive ? "Marked false positive" : "Mark false positive"}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <div className="board-foot">
              <span>
                Showing {rows.length} of {events.length}
              </span>
              <span>Full snippets kept 90 days</span>
            </div>
          </>
        )}
      </section>
    </div>
  );
}
