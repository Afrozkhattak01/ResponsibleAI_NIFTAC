import { useEffect, useMemo, useState } from "react";
import {
  addPersonnel,
  addProject,
  addStructuredIdPattern,
  createAdmin,
  createDepartment,
  updateDepartment,
  deleteStructuredIdPattern,
  getAdmins,
  getConfigAuditLog,
  getDepartmentId,
  getDepartments,
  getMonitoringConfig,
  getPersonnel,
  getProjects,
  getStructuredIdPatterns,
  isSuperAdmin,
  updateAdminPermissions,
  updateMonitoringConfig,
} from "../lib/api";
import useScrollSpy from "../hooks/useScrollSpy";

const DEFAULT_CONFIG = {
  web_extension_enabled: true,
  desktop_discovery_enabled: true,
  desktop_pii_monitoring_enabled: true,
};

function formatStamp(iso) {
  const d = new Date(iso);
  return `${d.toLocaleDateString("en-GB", { day: "2-digit", month: "short", year: "numeric" })}, ${d.toLocaleTimeString(
    "en-GB",
    { hour: "2-digit", minute: "2-digit" },
  )}`;
}

function SectionHeading({ ordinal, title, desc, aside }) {
  return (
    <header className="config-head">
      <p className="section-ordinal">{ordinal}</p>
      <div className="config-head-text">
        <h2 className="section-title">{title}</h2>
        {desc && <p className="section-desc">{desc}</p>}
      </div>
      {aside}
    </header>
  );
}

/* ------------------------------------------------------------- monitoring */

function MonitoringSection({ departmentId, departments }) {
  const [selectedDept, setSelectedDept] = useState(departmentId || "");
  const [config, setConfig] = useState(DEFAULT_CONFIG);
  const [locked, setLocked] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(null);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (!selectedDept) return;
    setLocked(false);
    setError(null);
    getMonitoringConfig("department", selectedDept)
      .then((cfg) => setConfig(cfg || DEFAULT_CONFIG))
      .catch(() => setConfig(DEFAULT_CONFIG));
  }, [selectedDept]);

  async function save(next) {
    setConfig(next);
    setSaving(true);
    setError(null);
    setSaved(false);
    try {
      await updateMonitoringConfig({ scope_type: "department", scope_id: selectedDept, ...next });
      setSaved(true);
      setTimeout(() => setSaved(false), 2000);
    } catch (err) {
      if (err.status === 403) {
        setLocked(true);
        setError("Your configuration permission has been disabled by the Super Admin.");
      } else {
        setError(err.message);
      }
    } finally {
      setSaving(false);
    }
  }

  const TOGGLES = [
    ["web_extension_enabled", "Browser extension monitoring"],
    ["desktop_discovery_enabled", "Desktop AI discovery"],
    ["desktop_pii_monitoring_enabled", "Desktop PII monitoring"],
  ];

  return (
    <>
      <SectionHeading
        ordinal="01"
        title="Monitoring"
        desc="Rules below apply to the selected department. Organisation defaults are read-only — the API stores overrides per department."
        aside={saved ? <span className="saved-flag">Saved</span> : null}
      />

      {isSuperAdmin() && (
        <div className="scope-field">
          <p className="sub-label" style={{ marginTop: 0 }}>
            Department scope
          </p>
          <select className="underline-select" value={selectedDept} onChange={(e) => setSelectedDept(e.target.value)}>
            <option value="">Organisation defaults</option>
            {departments.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}
              </option>
            ))}
          </select>
        </div>
      )}

      {locked && <p className="notice">🔒 {error}</p>}
      {error && !locked && <p className="error-msg" style={{ marginTop: 18 }}>{error}</p>}

      {selectedDept ? (
        <div style={{ marginTop: 26 }}>
          {TOGGLES.map(([key, label]) => (
            <label className="toggle-row" key={key}>
              <span>{label}</span>
              <input
                type="checkbox"
                checked={config[key]}
                disabled={saving || locked}
                onChange={(e) => save({ ...config, [key]: e.target.checked })}
              />
            </label>
          ))}
        </div>
      ) : (
        <div style={{ marginTop: 26 }}>
          {TOGGLES.map(([key, label]) => (
            <div className="toggle-row" key={key}>
              <span className="muted">{label}</span>
              <input type="checkbox" checked={DEFAULT_CONFIG[key]} disabled readOnly />
            </div>
          ))}
          <p className="notice">
            These are the built-in system defaults. Pick a department above to store an override — there is no
            organisation-wide config scope in the API.
          </p>
        </div>
      )}
    </>
  );
}

/* ------------------------------------------------- personnel and projects */

function GazetteerSection({ departmentId }) {
  const [personnel, setPersonnel] = useState([]);
  const [projects, setProjects] = useState([]);
  const [fullName, setFullName] = useState("");
  const [projectName, setProjectName] = useState("");
  const [codenames, setCodenames] = useState("");
  const [error, setError] = useState(null);

  function refresh() {
    getPersonnel().then(setPersonnel).catch((err) => setError(err.message));
    getProjects().then(setProjects).catch((err) => setError(err.message));
  }

  useEffect(refresh, []);

  async function handleAddPersonnel(e) {
    e.preventDefault();
    setError(null);
    try {
      await addPersonnel({ full_name: fullName, department_id: departmentId || null });
      setFullName("");
      refresh();
    } catch (err) {
      setError(err.message);
    }
  }

  async function handleAddProject(e) {
    e.preventDefault();
    setError(null);
    try {
      await addProject({
        project_name: projectName,
        codenames: codenames.split(",").map((c) => c.trim()).filter(Boolean),
        department_id: departmentId || null,
      });
      setProjectName("");
      setCodenames("");
      refresh();
    } catch (err) {
      setError(err.message);
    }
  }

  return (
    <>
      <SectionHeading
        ordinal="02"
        title="Personnel and projects"
        desc="Stage 1 flags a prompt when any of these appears in text sent to an AI tool. Partial and misspelled forms count."
      />
      {error && <p className="error-msg" style={{ marginTop: 18 }}>{error}</p>}

      <p className="sub-label">Personnel</p>
      <form className="form-row" onSubmit={handleAddPersonnel}>
        <span className="grow">
          <input
            className="underline-input"
            placeholder="Full name, for example Ayesha Khan"
            value={fullName}
            onChange={(e) => setFullName(e.target.value)}
            required
          />
        </span>
        <button type="submit" className="btn-sm btn-solid">
          Add
        </button>
      </form>

      <table className="flat-table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Source</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {personnel.map((p) => (
            <tr key={p.id}>
              <td>{p.full_name}</td>
              <td className="mono-cell">{p.source}</td>
              <td />
            </tr>
          ))}
        </tbody>
      </table>
      {personnel.length === 0 && <p className="flat-empty">No personnel added yet.</p>}

      <p className="sub-label">Projects</p>
      <form className="form-row" onSubmit={handleAddProject}>
        <span className="grow">
          <input
            className="underline-input"
            placeholder="Project name"
            value={projectName}
            onChange={(e) => setProjectName(e.target.value)}
            required
          />
        </span>
        <span className="grow">
          <input
            className="underline-input"
            placeholder="Codenames, comma separated"
            value={codenames}
            onChange={(e) => setCodenames(e.target.value)}
          />
        </span>
        <button type="submit" className="btn-sm btn-solid">
          Add
        </button>
      </form>

      <table className="flat-table">
        <thead>
          <tr>
            <th>Project</th>
            <th>Codenames</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {projects.map((p) => (
            <tr key={p.id}>
              <td>{p.project_name}</td>
              <td>
                {(p.codenames || []).length ? (
                  (p.codenames || []).map((c) => (
                    <span className="codename" key={c}>
                      <span className="cat-dash">—</span>
                      {c}
                    </span>
                  ))
                ) : (
                  <span className="muted">—</span>
                )}
              </td>
              <td />
            </tr>
          ))}
        </tbody>
      </table>
      {projects.length === 0 && <p className="flat-empty">No projects added yet.</p>}
    </>
  );
}

/* ------------------------------------------------------ identifier patterns */

function PatternsSection({ departmentId }) {
  const [patterns, setPatterns] = useState([]);
  const [label, setLabel] = useState("");
  const [pattern, setPattern] = useState("");
  const [error, setError] = useState(null);

  function refresh() {
    getStructuredIdPatterns().then(setPatterns).catch((err) => setError(err.message));
  }

  useEffect(refresh, []);

  async function handleAdd(e) {
    e.preventDefault();
    setError(null);
    try {
      await addStructuredIdPattern({ label, pattern, department_id: departmentId || null });
      setLabel("");
      setPattern("");
      refresh();
    } catch (err) {
      setError(err.message);
    }
  }

  async function handleDelete(id) {
    try {
      await deleteStructuredIdPattern(id);
      refresh();
    } catch (err) {
      setError(err.message);
    }
  }

  return (
    <>
      <SectionHeading
        ordinal="03"
        title="Identifier patterns"
        desc="Structured formats such as a national ID number, flagged on an exact match."
      />
      {error && <p className="error-msg" style={{ marginTop: 18 }}>{error}</p>}

      <form className="form-row" style={{ marginTop: 26 }} onSubmit={handleAdd}>
        <span className="grow">
          <input
            className="underline-input"
            placeholder="Label, for example CNIC"
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            required
          />
        </span>
        <span className="grow" style={{ flex: 2 }}>
          <input
            className="underline-input mono"
            placeholder={String.raw`Regex, for example \d{5}-\d{7}-\d`}
            value={pattern}
            onChange={(e) => setPattern(e.target.value)}
            required
          />
        </span>
        <button type="submit" className="btn-sm btn-solid">
          Add
        </button>
      </form>

      <table className="flat-table">
        <thead>
          <tr>
            <th>Label</th>
            <th>Pattern</th>
            <th>Scope</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {patterns.map((p) => (
            <tr key={p.id}>
              <td>{p.label}</td>
              <td className="mono-cell">{p.pattern}</td>
              <td className="mono-cell">{p.department_id ? "department" : "organisation"}</td>
              <td>
                <button className="danger-btn" onClick={() => handleDelete(p.id)}>
                  Delete
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {patterns.length === 0 && (
        <p className="flat-empty">No patterns configured. Add one to switch Stage 1 identifier matching on.</p>
      )}
    </>
  );
}

/* ------------------------------------------------------------- departments */

// AlertWebhookCell sets or removes a department's own alert webhook. The
// API never returns the URL (it is a credential), only whether one is set.
function AlertWebhookCell({ department, onChanged }) {
  const [editing, setEditing] = useState(false);
  const [url, setUrl] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(null);

  async function save(value) {
    setBusy(true);
    setError(null);
    try {
      await updateDepartment(department.id, { alert_webhook_url: value });
      setEditing(false);
      setUrl("");
      onChanged();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  if (editing) {
    return (
      <form
        className="form-row"
        onSubmit={(e) => {
          e.preventDefault();
          save(url);
        }}
      >
        <span className="grow">
          <input
            id={`webhook-${department.id}`}
            className="underline-input"
            type="url"
            placeholder="https://hooks.slack.com/…"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            required
          />
        </span>
        <button type="submit" className="btn-sm btn-solid" disabled={busy}>
          Save
        </button>
        <button type="button" className="btn-sm btn-outline" onClick={() => setEditing(false)} disabled={busy}>
          Cancel
        </button>
        {error && <span className="error-msg">{error}</span>}
      </form>
    );
  }

  return (
    <span className="chip-row">
      <span className="muted">{department.alert_webhook_configured ? "Alert webhook set" : "No alert webhook"}</span>
      <button type="button" className="btn-sm btn-outline" onClick={() => setEditing(true)}>
        {department.alert_webhook_configured ? "Replace" : "Add webhook"}
      </button>
      {department.alert_webhook_configured && (
        <button type="button" className="btn-sm btn-outline" onClick={() => save("")} disabled={busy}>
          Remove
        </button>
      )}
      {error && <span className="error-msg">{error}</span>}
    </span>
  );
}

function DepartmentsSection({ departments, onChanged }) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [error, setError] = useState(null);

  async function handleCreate(e) {
    e.preventDefault();
    setError(null);
    try {
      await createDepartment({ name, description });
      setName("");
      setDescription("");
      onChanged();
    } catch (err) {
      setError(err.message);
    }
  }

  return (
    <>
      <SectionHeading
        ordinal="04"
        title="Departments"
        desc="Descriptions feed Stage 2 context, so keep them specific about the work the team does. A department's alert webhook receives its findings as they happen, in addition to the organisation-wide channel."
      />
      {error && <p className="error-msg" style={{ marginTop: 18 }}>{error}</p>}

      <form className="form-row" style={{ marginTop: 26 }} onSubmit={handleCreate}>
        <span className="grow">
          <input
            className="underline-input"
            placeholder="Name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            required
          />
        </span>
        <span className="grow" style={{ flex: 2 }}>
          <input
            className="underline-input"
            placeholder="Description"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
        </span>
        <button type="submit" className="btn-sm btn-solid">
          Create
        </button>
      </form>

      <table className="flat-table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Description</th>
            <th>Alerts</th>
          </tr>
        </thead>
        <tbody>
          {departments.map((d) => (
            <tr key={d.id}>
              <td>{d.name}</td>
              <td className="muted">{d.description || "—"}</td>
              <td>
                <AlertWebhookCell department={d} onChanged={onChanged} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {departments.length === 0 && <p className="flat-empty">No departments yet.</p>}
    </>
  );
}

/* ---------------------------------------------------------- admin accounts */

function AdminsSection({ departments }) {
  const [admins, setAdmins] = useState([]);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [departmentId, setDepartmentId] = useState("");
  const [error, setError] = useState(null);

  function refresh() {
    getAdmins().then(setAdmins).catch((err) => setError(err.message));
  }

  useEffect(refresh, []);

  async function handleCreate(e) {
    e.preventDefault();
    setError(null);
    try {
      await createAdmin({ username, password, department_id: departmentId });
      setUsername("");
      setPassword("");
      setDepartmentId("");
      refresh();
    } catch (err) {
      setError(err.message);
    }
  }

  async function toggleCanConfigure(admin) {
    try {
      await updateAdminPermissions(admin.id, { can_configure: !admin.can_configure });
      refresh();
    } catch (err) {
      setError(err.message);
    }
  }

  const departmentName = (id) => departments.find((d) => d.id === id)?.name ?? "—";

  return (
    <>
      <SectionHeading
        ordinal="05"
        title="Admin accounts"
        desc="Department admins see only their own department. Super admins see everything and can edit this page."
      />
      {error && <p className="error-msg" style={{ marginTop: 18 }}>{error}</p>}

      <form className="form-row" style={{ marginTop: 26 }} onSubmit={handleCreate}>
        <span className="grow">
          <input
            className="underline-input"
            placeholder="Work email"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            required
          />
        </span>
        <span className="grow">
          <input
            className="underline-input"
            type="password"
            placeholder="Temporary password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
        </span>
        <span className="grow">
          <select
            className="underline-select"
            value={departmentId}
            onChange={(e) => setDepartmentId(e.target.value)}
            required
          >
            <option value="">Department</option>
            {departments.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}
              </option>
            ))}
          </select>
        </span>
        <button type="submit" className="btn-sm btn-solid">
          Create
        </button>
      </form>

      <table className="flat-table">
        <thead>
          <tr>
            <th>Username</th>
            <th>Role</th>
            <th>Department</th>
            <th>Can configure</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          {admins.map((a) => (
            <tr key={a.id}>
              <td className="mono-cell" style={{ color: "var(--ink)" }}>
                {a.username}
              </td>
              <td className="mono-cell">{a.role}</td>
              <td className="muted">{a.role === "super_admin" ? "All departments" : departmentName(a.department_id)}</td>
              <td className="muted">
                {a.role === "super_admin" ? "Full access" : a.can_configure ? "Enabled" : "Disabled"}
              </td>
              <td>
                {a.role !== "super_admin" && (
                  <button className="danger-btn" onClick={() => toggleCanConfigure(a)}>
                    {a.can_configure ? "Revoke" : "Grant"}
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {admins.length === 0 && <p className="flat-empty">No admin accounts yet.</p>}
    </>
  );
}

/* --------------------------------------------------------------- audit log */

function AuditLogSection({ entries, error, accountName }) {
  return (
    <>
      <SectionHeading ordinal="06" title="Audit log" desc="Every change made on this page, with the account that made it." />
      {error && <p className="error-msg" style={{ marginTop: 18 }}>{error}</p>}

      <table className="flat-table">
        <thead>
          <tr>
            <th>Time</th>
            <th>Account</th>
            <th>Change</th>
          </tr>
        </thead>
        <tbody>
          {entries.map((e) => (
            <tr key={e.id ?? `${e.changed_at}-${e.field_changed}`}>
              <td className="mono-cell" style={{ color: "var(--ink)" }}>
                {formatStamp(e.changed_at)}
              </td>
              <td className="mono-cell">{accountName(e.changed_by)}</td>
              <td>
                <span className="mono-cell">{e.field_changed}</span>{" "}
                <span className="muted">
                  {String(e.old_value)} → {String(e.new_value)}
                </span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {entries.length === 0 && <p className="flat-empty">Nothing recorded yet. Changes appear here as soon as you save.</p>}
    </>
  );
}

/* ------------------------------------------------------------------- page */

export default function Configuration() {
  const [departments, setDepartments] = useState([]);
  const [auditEntries, setAuditEntries] = useState([]);
  const [auditError, setAuditError] = useState(null);
  const [error, setError] = useState(null);

  function refreshDepartments() {
    getDepartments().then(setDepartments).catch((err) => setError(err.message));
  }

  const [accounts, setAccounts] = useState([]);

  useEffect(refreshDepartments, []);
  useEffect(() => {
    getConfigAuditLog().then(setAuditEntries).catch((err) => setAuditError(err.message));
    // Only to resolve audit-log UUIDs into usernames; a department admin may
    // not be allowed to list accounts, in which case we fall back to the id.
    getAdmins().then(setAccounts).catch(() => setAccounts([]));
  }, []);

  function accountName(id) {
    if (!id) return "system";
    return accounts.find((a) => a.id === id)?.username ?? `${String(id).slice(0, 8)}…`;
  }

  const superAdmin = isSuperAdmin();

  // Built from what actually renders — listing a section the current role
  // cannot see would give the nav a link that scrolls nowhere.
  const sections = useMemo(() => {
    const list = [
      { id: "monitoring", label: "Monitoring" },
      { id: "gazetteer", label: "Personnel and projects" },
      { id: "patterns", label: "Identifier patterns" },
    ];
    if (superAdmin) {
      list.push({ id: "departments", label: "Departments" }, { id: "admins", label: "Admin accounts" });
    }
    list.push({ id: "audit", label: "Audit log" });
    return list;
  }, [superAdmin]);

  const ids = useMemo(() => sections.map((s) => s.id), [sections]);
  const [active, goTo, refs] = useScrollSpy(ids);

  const lastChange = auditEntries.length
    ? auditEntries.reduce((a, b) => (new Date(a.changed_at) > new Date(b.changed_at) ? a : b)).changed_at
    : null;

  const deptId = getDepartmentId();

  return (
    <div>
      <header className="head">
        <div>
          <p className="eyebrow">Detection rules</p>
          <h1 className="h1">Configuration</h1>
          <p className="subline">
            What the monitor treats as sensitive, who administers it, and which departments it applies to.
          </p>
        </div>
        <div className="head-meta">
          <p className="head-meta-label">Last change</p>
          <span className="head-meta-value">{lastChange ? formatStamp(lastChange) : "—"}</span>
        </div>
      </header>

      <hr className="page-rule" />

      {error && <p className="error-msg" style={{ marginTop: 18 }}>{error}</p>}

      <div className="config-layout">
        <nav className="side-nav" aria-label="Configuration sections">
          <p className="side-nav-label">Sections</p>
          <ul className="side-nav-list">
            {sections.map((s) => (
              <li key={s.id}>
                <button
                  type="button"
                  className={`side-link${active === s.id ? " is-active" : ""}`}
                  aria-current={active === s.id ? "true" : undefined}
                  onClick={() => goTo(s.id)}
                >
                  {s.label}
                </button>
              </li>
            ))}
          </ul>
        </nav>

        <div>
          <section
            id="monitoring"
            className="config-section"
            ref={(el) => {
              refs.current.monitoring = el;
            }}
          >
            <MonitoringSection departmentId={deptId} departments={departments} />
          </section>

          <section
            id="gazetteer"
            className="config-section"
            ref={(el) => {
              refs.current.gazetteer = el;
            }}
          >
            <GazetteerSection departmentId={deptId} />
          </section>

          <section
            id="patterns"
            className="config-section"
            ref={(el) => {
              refs.current.patterns = el;
            }}
          >
            <PatternsSection departmentId={deptId} />
          </section>

          {superAdmin && (
            <>
              <section
                id="departments"
                className="config-section"
                ref={(el) => {
                  refs.current.departments = el;
                }}
              >
                <DepartmentsSection departments={departments} onChanged={refreshDepartments} />
              </section>

              <section
                id="admins"
                className="config-section"
                ref={(el) => {
                  refs.current.admins = el;
                }}
              >
                <AdminsSection departments={departments} />
              </section>
            </>
          )}

          <section
            id="audit"
            className="config-section"
            ref={(el) => {
              refs.current.audit = el;
            }}
          >
            <AuditLogSection entries={auditEntries} error={auditError} accountName={accountName} />
          </section>
        </div>
      </div>
    </div>
  );
}
