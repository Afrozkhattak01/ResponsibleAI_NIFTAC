import { useEffect, useState } from "react";
import { getInsights } from "../lib/api";

export default function Insights() {
  const [bulletins, setBulletins] = useState([]);
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    getInsights()
      .then(setBulletins)
      .catch((err) => setError(err.message))
      .finally(() => setLoading(false));
  }, []);

  return (
    <div>
      <h1 className="mb-1 text-xl font-semibold text-slate-900">Insights</h1>
      <p className="mb-4 text-sm text-slate-500">
        Periodic AI-generated summaries of flagged activity. Interpretation only — verify against the PII Leakage
        Board before acting.
      </p>
      {error && <p className="mb-3 text-sm text-red-600">{error}</p>}
      {loading ? (
        <p className="text-sm text-slate-500">Loading…</p>
      ) : bulletins.length === 0 ? (
        <p className="py-8 text-center text-sm text-slate-500">No bulletins generated yet</p>
      ) : (
        <div className="space-y-3">
          {bulletins.map((b) => (
            <div key={b.id} className="rounded-lg border border-slate-200 bg-white p-4">
              <div className="mb-1 flex items-center justify-between">
                <span className="text-xs font-medium uppercase tracking-wide text-slate-500">
                  {b.department_id ? "Department" : "Organization-wide"}
                </span>
                <span className="text-xs text-slate-400">{new Date(b.generated_at).toLocaleString()}</span>
              </div>
              <p className="text-sm text-slate-800">{b.summary_text}</p>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
