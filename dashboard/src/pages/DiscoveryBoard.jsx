import { useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { getDiscoveryStats, getDiscoveryToolEndpoints, getEndpoints } from "../lib/api";

const OS_LABEL = { windows: "Windows", macos: "macOS", ubuntu: "Ubuntu" };

function formatScan(iso) {
  const d = new Date(iso);
  const date = d.toLocaleDateString("en-GB", { day: "2-digit", month: "short" });
  return `${date}, ${d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" })}`;
}

function formatStamp(iso) {
  const d = new Date(iso);
  return `${d.toLocaleDateString("en-GB", { day: "2-digit", month: "short", year: "numeric" })}, ${d.toLocaleTimeString(
    "en-GB",
    { hour: "2-digit", minute: "2-digit" },
  )}`;
}

export default function DiscoveryBoard() {
  const [searchParams, setSearchParams] = useSearchParams();
  const catalogId = searchParams.get("catalog_id");
  const toolName = searchParams.get("tool_name");

  const [stats, setStats] = useState([]);
  const [endpoints, setEndpoints] = useState([]);
  const [coverage, setCoverage] = useState({});
  const [drillEndpoints, setDrillEndpoints] = useState([]);
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(true);
  const navigate = useNavigate();

  useEffect(() => {
    let cancelled = false;
    setLoading(true);

    Promise.all([getDiscoveryStats(), getEndpoints()])
      .then(async ([toolStats, eps]) => {
        if (cancelled) return;
        setStats(toolStats);
        setEndpoints(eps);

        // One request per tool, not per endpoint — the tool count stays small
        // while a fleet grows into the hundreds.
        const lists = await Promise.all(
          toolStats.map((t) =>
            getDiscoveryToolEndpoints(t.catalog_id)
              .then((rows) => [t.catalog_id, new Set(rows.map((r) => r.id))])
              .catch(() => [t.catalog_id, new Set()]),
          ),
        );
        if (!cancelled) setCoverage(Object.fromEntries(lists));
      })
      .catch((err) => !cancelled && setError(err.message))
      .finally(() => !cancelled && setLoading(false));

    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (!catalogId) return;
    getDiscoveryToolEndpoints(catalogId).then(setDrillEndpoints).catch((err) => setError(err.message));
  }, [catalogId]);

  const coveredCount = useMemo(
    () => endpoints.filter((e) => Object.values(coverage).some((set) => set.has(e.id))).length,
    [endpoints, coverage],
  );

  const categoryCount = useMemo(
    () => new Set(stats.map((s) => s.category).filter(Boolean)).size,
    [stats],
  );

  // No fleet-wide scan timestamp is exposed, so the most recent check-in is the
  // closest honest proxy for "when did we last hear anything".
  const lastScan = useMemo(() => {
    const stamps = endpoints.map((e) => e.last_heartbeat).filter(Boolean).map((s) => new Date(s).getTime());
    return stamps.length ? new Date(Math.max(...stamps)).toISOString() : null;
  }, [endpoints]);

  if (loading) return <p className="state-msg">Loading…</p>;
  if (error && !stats.length) return <p className="error-msg">{error}</p>;

  if (catalogId) {
    return (
      <div>
        <nav className="breadcrumb">
          <button className="crumb-link link-btn" onClick={() => setSearchParams({})}>
            <span aria-hidden="true">‹</span> System discovery board
          </button>
          <span className="crumb-sep">/</span>
          <span className="crumb-current">{toolName}</span>
        </nav>

        <header className="head">
          <div>
            <p className="eyebrow">Tool reach</p>
            <h1 className="h1">{toolName}</h1>
            <p className="subline">Every machine this tool was found on.</p>
          </div>
        </header>

        <section className="board" style={{ marginTop: 26 }}>
          {drillEndpoints.length === 0 ? (
            <p className="state-msg">No endpoints currently running this tool</p>
          ) : (
            <>
              <div className="board-scroll">
                <table className="data-grid">
                  <thead>
                    <tr>
                      <th>Endpoint</th>
                      <th>OS</th>
                      <th>Agent</th>
                    </tr>
                  </thead>
                  <tbody>
                    {drillEndpoints.map((e) => (
                      <tr key={e.id} className="is-clickable" onClick={() => navigate(`/profiles/${e.id}`)}>
                        <td>
                          <span className="hostname">{e.pc_name}</span>
                        </td>
                        <td>{OS_LABEL[e.os] ?? e.os}</td>
                        <td>
                          {e.agent_version ? (
                            <span className="version-chip">{e.agent_version}</span>
                          ) : (
                            <span className="muted">None</span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div className="board-foot">
                <span>
                  {drillEndpoints.length} {drillEndpoints.length === 1 ? "endpoint" : "endpoints"}
                </span>
              </div>
            </>
          )}
        </section>
      </div>
    );
  }

  return (
    <div>
      <header className="head">
        <div>
          <p className="eyebrow">Installed software</p>
          <h1 className="h1">System discovery board</h1>
          <p className="subline">AI capable tools the agent found, and which machines they sit on.</p>
        </div>

        <div className="figures">
          <div className="figure">
            <p className="figure-label">Tools found</p>
            <span className="figure-value">{stats.length}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Endpoints covered</p>
            <span className="figure-value">{coveredCount}</span>
            <span className="figure-unit">of {endpoints.length}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Categories</p>
            <span className="figure-value">{categoryCount}</span>
          </div>
          <div className="figure">
            <p className="figure-label">Last check-in</p>
            <span className="figure-value" style={{ fontSize: 19 }}>
              {lastScan ? formatScan(lastScan) : "—"}
            </span>
          </div>
        </div>
      </header>

      <section className="card">
        <div className="card-head">
          <div className="card-title">
            <h2>Coverage</h2>
            <span className="eyebrow" style={{ margin: 0 }}>
              Tools against endpoints
            </span>
          </div>
          <div className="legend">
            <span className="legend-item">
              <span className="legend-swatch" /> Installed
            </span>
            <span className="legend-item">
              <span className="legend-swatch is-off" /> Not seen
            </span>
          </div>
        </div>

        {stats.length === 0 ? (
          <p className="state-msg">No AI tools discovered across the fleet yet</p>
        ) : (
          <>
            <div className="board-scroll">
              <table className="matrix">
                <thead>
                  <tr>
                    <th />
                    {endpoints.map((e) => (
                      <th key={e.id}>
                        {e.pc_name}
                        <span className="matrix-ep-state">{e.last_heartbeat ? "Reporting" : "Awaiting"}</span>
                      </th>
                    ))}
                    <th className="matrix-reach-head">Reach</th>
                  </tr>
                </thead>
                <tbody>
                  {stats.map((tool) => {
                    const present = coverage[tool.catalog_id] ?? new Set();
                    return (
                      <tr key={tool.catalog_id}>
                        <td>
                          <Link
                            className="matrix-tool pc-link"
                            to={`?catalog_id=${tool.catalog_id}&tool_name=${encodeURIComponent(
                              tool.product_name_guess || "",
                            )}`}
                            style={{ fontFamily: "var(--font-body)" }}
                          >
                            {tool.product_name_guess || "Unclassified"}
                          </Link>
                          {tool.category && (
                            <span className="matrix-cat">
                              <span className="cat-dash">—</span>
                              {tool.category}
                            </span>
                          )}
                        </td>

                        {endpoints.map((e) => {
                          const on = present.has(e.id);
                          return (
                            <td key={e.id}>
                              <span
                                className={`cell ${on ? "cell-on" : "cell-off"}`}
                                title={
                                  on
                                    ? e.last_heartbeat
                                      ? `${e.pc_name} — last check-in ${formatStamp(e.last_heartbeat)}`
                                      : `${e.pc_name} — no check-in recorded`
                                    : `${tool.product_name_guess || "This tool"} not seen on ${e.pc_name}`
                                }
                              >
                                {on ? "Installed" : "Not seen"}
                              </span>
                            </td>
                          );
                        })}

                        <td className="matrix-reach">
                          {present.size}/{endpoints.length}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            <div className="board-foot">
              <span>
                {stats.length} {stats.length === 1 ? "tool" : "tools"} across {endpoints.length}{" "}
                {endpoints.length === 1 ? "endpoint" : "endpoints"}
              </span>
              <span>Hover a cell for the last check-in</span>
            </div>
          </>
        )}
      </section>
    </div>
  );
}
