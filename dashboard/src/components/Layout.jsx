import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { clearToken, getRole, isSuperAdmin } from "../lib/api";
import BrandMark from "./BrandMark";

const tabClass = ({ isActive }) => `tab${isActive ? " is-active" : ""}`;

const NAV = [
  { to: "/", end: true, label: "Endpoints" },
  { to: "/pii", label: "PII leakage board" },
  { to: "/discovery", label: "System discovery board" },
  { to: "/insights", label: "Insights" },
  { to: "/config", label: "Configuration" },
];

export default function Layout() {
  const navigate = useNavigate();
  const role = getRole();

  function handleLogout() {
    clearToken();
    navigate("/login");
  }

  return (
    <>
      <nav className="nav">
        <div className="shell nav-inner">
          <NavLink to="/" end className="brand">
            <BrandMark />
            <span>
              <span className="brand-name">AI Usage Monitor</span>
              <span className="brand-sub">NIFTAC</span>
            </span>
          </NavLink>

          <div className="nav-tabs">
            {NAV.map((item) => (
              <NavLink key={item.to} to={item.to} end={item.end} className={tabClass}>
                {item.label}
              </NavLink>
            ))}
          </div>

          <div className="nav-right">
            <span className="role-pill">{isSuperAdmin() ? "Super Admin" : role === "admin" ? "Admin" : ""}</span>
            <button onClick={handleLogout} className="link-btn">
              Log out
            </button>
          </div>
        </div>
      </nav>

      <main className="shell page">
        <Outlet />
      </main>
    </>
  );
}
