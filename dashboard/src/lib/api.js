const TOKEN_KEY = "ai_monitor_admin_token";
const MUST_CHANGE_PASSWORD_KEY = "ai_monitor_must_change_password";
const ROLE_KEY = "ai_monitor_role";
const DEPARTMENT_ID_KEY = "ai_monitor_department_id";

export function getToken() {
  return localStorage.getItem(TOKEN_KEY);
}

function setToken(token) {
  localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(MUST_CHANGE_PASSWORD_KEY);
  localStorage.removeItem(ROLE_KEY);
  localStorage.removeItem(DEPARTMENT_ID_KEY);
}

export function mustChangePassword() {
  return localStorage.getItem(MUST_CHANGE_PASSWORD_KEY) === "true";
}

function setMustChangePassword(value) {
  localStorage.setItem(MUST_CHANGE_PASSWORD_KEY, String(value));
}

// getRole/getDepartmentId are UI-convenience only (nav visibility, default
// scope) — every actual permission decision is still enforced server-side
// on each request, never trusted from what's cached here.
export function getRole() {
  return localStorage.getItem(ROLE_KEY);
}

export function isSuperAdmin() {
  return getRole() === "super_admin";
}

export function getDepartmentId() {
  return localStorage.getItem(DEPARTMENT_ID_KEY) || null;
}

class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

async function request(path, options = {}) {
  const token = getToken();
  const headers = { "Content-Type": "application/json", ...options.headers };
  if (token) headers.Authorization = `Bearer ${token}`;

  const res = await fetch(`/api/v1${path}`, { ...options, headers });

  if (res.status === 401) {
    clearToken();
    throw new ApiError(401, "Session expired, please log in again");
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new ApiError(res.status, body.detail || "Request failed");
  }
  if (res.status === 204) return null;
  const contentType = res.headers.get("content-type") || "";
  return contentType.includes("application/json") ? res.json() : res.text();
}

// -------------------------------------------------------------- auth -----

export async function login(username, password) {
  const body = await request("/auth/login", {
    method: "POST",
    body: JSON.stringify({ username, password }),
  });
  setToken(body.access_token);
  setMustChangePassword(body.must_change_password);
  localStorage.setItem(ROLE_KEY, body.role);
  if (body.department_id) localStorage.setItem(DEPARTMENT_ID_KEY, body.department_id);
  else localStorage.removeItem(DEPARTMENT_ID_KEY);
  return body;
}

export async function changePassword(currentPassword, newPassword) {
  const body = await request("/auth/change-password", {
    method: "POST",
    body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
  });
  // The pre-change token is only good for this call; the server returns a
  // fresh one that the rest of the API accepts.
  if (body && body.access_token) setToken(body.access_token);
  setMustChangePassword(false);
  return body;
}

// --------------------------------------------------------- endpoints -----

export function getEndpoints(departmentId) {
  const qs = departmentId ? `?department_id=${encodeURIComponent(departmentId)}` : "";
  return request(`/endpoints${qs}`);
}

export function getEndpointDetail(endpointId) {
  return request(`/endpoints/${endpointId}`);
}

// Revokes the endpoint's agent token so the PC (reinstalled, rebuilt, or a
// different machine reusing the name) can enroll again under this record.
export function resetEndpointEnrollment(endpointId) {
  return request(`/endpoints/${endpointId}/reset-enrollment`, { method: "POST" });
}

export function assignEndpointDepartment(endpointId, departmentId) {
  return request(`/endpoints/${endpointId}/department`, {
    method: "PATCH",
    body: JSON.stringify({ department_id: departmentId }),
  });
}

// -------------------------------------------------------------- pii ------

export function getPiiEvents(filters = {}) {
  const params = new URLSearchParams(Object.entries(filters).filter(([, v]) => v));
  const qs = params.toString();
  return request(`/events/pii${qs ? `?${qs}` : ""}`);
}

export function getPiiTrends(days = 14, departmentId) {
  const params = new URLSearchParams({ days });
  if (departmentId) params.set("department_id", departmentId);
  return request(`/pii-board/trends?${params.toString()}`);
}

export function reviewPiiEvent(eventId, patch) {
  return request(`/events/pii/${eventId}/review`, { method: "PATCH", body: JSON.stringify(patch) });
}

export function explainPiiEvent(eventId) {
  return request(`/events/pii/${eventId}/explain`, { method: "POST" });
}

// The export endpoint requires a real Authorization header (no query-param
// token support server-side, unlike the WebSocket route), so a plain
// download <a href> won't authenticate — fetch it and trigger the save
// client-side instead.
export async function downloadPiiEventsCsv() {
  const res = await fetch("/api/v1/events/pii/export", {
    headers: { Authorization: `Bearer ${getToken()}` },
  });
  if (!res.ok) throw new ApiError(res.status, "Export failed");
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `pii-events-${new Date().toISOString().slice(0, 10)}.csv`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

export function getWebSocketUrl(path) {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${window.location.host}/api/v1${path}?token=${encodeURIComponent(getToken())}`;
}

// -------------------------------------------------------- discovery ------

export function getDiscoveryStats(departmentId) {
  const qs = departmentId ? `?department_id=${encodeURIComponent(departmentId)}` : "";
  return request(`/discovery/stats${qs}`);
}

export function getDiscoveryToolEndpoints(catalogId, departmentId) {
  const qs = departmentId ? `?department_id=${encodeURIComponent(departmentId)}` : "";
  return request(`/discovery/tool/${catalogId}/endpoints${qs}`);
}

// -------------------------------------------------------- gazetteers -----

export function getPersonnel(departmentId) {
  const qs = departmentId ? `?department_id=${encodeURIComponent(departmentId)}` : "";
  return request(`/gazetteer/personnel${qs}`);
}

export function addPersonnel(entry) {
  return request("/gazetteer/personnel", { method: "POST", body: JSON.stringify(entry) });
}

export function getProjects(departmentId) {
  const qs = departmentId ? `?department_id=${encodeURIComponent(departmentId)}` : "";
  return request(`/gazetteer/projects${qs}`);
}

export function addProject(entry) {
  return request("/gazetteer/projects", { method: "POST", body: JSON.stringify(entry) });
}

export function getStructuredIdPatterns(departmentId) {
  const qs = departmentId ? `?department_id=${encodeURIComponent(departmentId)}` : "";
  return request(`/structured-id-patterns${qs}`);
}

export function addStructuredIdPattern(entry) {
  return request("/structured-id-patterns", { method: "POST", body: JSON.stringify(entry) });
}

export function deleteStructuredIdPattern(id) {
  return request(`/structured-id-patterns/${id}`, { method: "DELETE" });
}

// ----------------------------------------------------------- config ------

export function getMonitoringConfig(scopeType, scopeId) {
  return request(`/config?scope_type=${encodeURIComponent(scopeType)}&scope_id=${encodeURIComponent(scopeId)}`);
}

export function updateMonitoringConfig(payload) {
  return request("/config", { method: "PATCH", body: JSON.stringify(payload) });
}

export function getConfigAuditLog() {
  return request("/config/audit-log");
}

// ------------------------------------------------------- departments -----

export function getDepartments() {
  return request("/departments");
}

export function createDepartment(payload) {
  return request("/departments", { method: "POST", body: JSON.stringify(payload) });
}

export function updateDepartment(id, payload) {
  return request(`/departments/${id}`, { method: "PATCH", body: JSON.stringify(payload) });
}

// ------------------------------------------------------------ admins -----

export function getAdmins() {
  return request("/admins");
}

export function createAdmin(payload) {
  return request("/admins", { method: "POST", body: JSON.stringify(payload) });
}

export function updateAdminPermissions(adminId, payload) {
  return request(`/admins/${adminId}/permissions`, { method: "PATCH", body: JSON.stringify(payload) });
}

// ---------------------------------------------------------- insights -----

export function getInsights(departmentId) {
  const qs = departmentId ? `?department_id=${encodeURIComponent(departmentId)}` : "";
  return request(`/insights${qs}`);
}

export { ApiError };
