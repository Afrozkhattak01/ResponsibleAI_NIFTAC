import { Area, AreaChart, CartesianGrid, LabelList, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";

// One navy ramp instead of a red/orange/amber hue scale: severity is ordinal,
// so darker = worse reads correctly for everyone, including anyone who cannot
// separate red from amber. Stacked bands stay distinguishable by value.
const SEVERITY_COLORS = { critical: "#031838", high: "#3f6fa8", medium: "#a9c6e2" };
const CATEGORY_COLORS = {
  personnel_name: "#031838",
  project_name: "#0e3a72",
  department: "#2f6098",
  structured_id: "#6f9cc6",
  semantic: "#b9d0e6",
};

// Order matters for a stack: heaviest sits on the bottom so the darkest band
// anchors the baseline rather than floating on top of lighter ones.
const SEVERITY_ORDER = ["critical", "high", "medium"];
const CATEGORY_ORDER = ["personnel_name", "project_name", "department", "structured_id", "semantic"];

// Reshapes the backend's {days, by_severity|by_category} column format into
// the row-per-day format Recharts expects.
function toRows(days, series) {
  return days.map((date, i) => {
    const row = { date };
    for (const key of Object.keys(series)) {
      row[key] = series[key][i];
    }
    return row;
  });
}

function ChartTooltip({ active, payload, label }) {
  if (!active || !payload?.length) return null;
  const shown = payload.filter((p) => p.value > 0);
  if (!shown.length) return null;
  return (
    <div className="tooltip">
      <p className="tooltip-day">{label}</p>
      {shown.map((p) => (
        <div key={p.dataKey} className="tooltip-row">
          <span className="tooltip-swatch" style={{ background: p.color }} />
          {p.value} {p.dataKey}
        </div>
      ))}
    </div>
  );
}

export default function TrendChart({ trends, mode }) {
  if (!trends) return null;

  const series = mode === "category" ? trends.by_category : trends.by_severity;
  const colors = mode === "category" ? CATEGORY_COLORS : SEVERITY_COLORS;
  const order = mode === "category" ? CATEGORY_ORDER : SEVERITY_ORDER;
  const keys = order.filter((k) => k in series);
  const rows = toRows(trends.days, series);
  const lastIndex = rows.length - 1;

  return (
    <div style={{ height: 340 }}>
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={rows} margin={{ top: 16, right: 132, bottom: 8, left: 4 }}>
          <CartesianGrid strokeDasharray="2 4" vertical={false} stroke="#c6d7ed" />
          <XAxis
            dataKey="date"
            tickFormatter={(d) => d.slice(8)}
            tick={{ className: "chart-tick" }}
            tickLine={false}
            axisLine={{ stroke: "#c6d7ed" }}
            tickMargin={12}
          />
          <YAxis
            allowDecimals={false}
            tick={{ className: "chart-tick" }}
            tickLine={false}
            axisLine={false}
            width={38}
          />
          <Tooltip content={<ChartTooltip />} cursor={{ stroke: "#afc8e3", strokeDasharray: "3 3" }} />
          {keys.map((key) => (
            <Area
              key={key}
              type="monotone"
              dataKey={key}
              stackId="1"
              stroke={colors[key]}
              strokeWidth={1.5}
              fill={colors[key]}
              fillOpacity={0.9}
              isAnimationActive={false}
            >
              {/* One label per series, pinned to the final day, so the bands are
                  named in place instead of in a legend the eye has to map back. */}
              <LabelList
                dataKey={key}
                content={({ x, y, value, index }) =>
                  index === lastIndex && value > 0 ? (
                    <text x={x + 14} y={y} dy={5} className="chart-label">
                      {value} {key}
                    </text>
                  ) : null
                }
              />
            </Area>
          ))}
        </AreaChart>
      </ResponsiveContainer>
    </div>
  );
}
