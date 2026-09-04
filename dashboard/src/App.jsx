import { Navigate, Route, BrowserRouter as Router, Routes } from "react-router-dom";
import { getToken, mustChangePassword } from "./lib/api";
import Layout from "./components/Layout";
import Login from "./pages/Login";
import ChangePassword from "./pages/ChangePassword";
import Profiles from "./pages/Profiles";
import ProfileDetail from "./pages/ProfileDetail";
import PiiBoard from "./pages/PiiBoard";
import DiscoveryBoard from "./pages/DiscoveryBoard";
import Configuration from "./pages/Configuration";
import Insights from "./pages/Insights";

function RequireAuth({ children }) {
  if (!getToken()) return <Navigate to="/login" replace />;
  if (mustChangePassword()) return <Navigate to="/change-password" replace />;
  return children;
}

function RequireAuthOnly({ children }) {
  return getToken() ? children : <Navigate to="/login" replace />;
}

export default function App() {
  return (
    <Router>
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route
          path="/change-password"
          element={
            <RequireAuthOnly>
              <ChangePassword />
            </RequireAuthOnly>
          }
        />
        <Route
          element={
            <RequireAuth>
              <Layout />
            </RequireAuth>
          }
        >
          <Route path="/" element={<Profiles />} />
          <Route path="/profiles/:id" element={<ProfileDetail />} />
          <Route path="/pii" element={<PiiBoard />} />
          <Route path="/discovery" element={<DiscoveryBoard />} />
          <Route path="/insights" element={<Insights />} />
          <Route path="/config" element={<Configuration />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Router>
  );
}
