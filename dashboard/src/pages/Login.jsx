import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { login } from "../lib/api";
import BrandMark from "../components/BrandMark";

export default function Login() {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState(null);
  const [submitting, setSubmitting] = useState(false);
  const navigate = useNavigate();

  async function handleSubmit(e) {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await login(username, password);
      navigate("/");
    } catch (err) {
      setError(err.message);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="auth">
      <form onSubmit={handleSubmit} className="auth-card">
        <div className="auth-brand">
          <BrandMark />
          <span>
            <span className="brand-name">AI Usage Monitor</span>
            <span className="brand-sub">NIFTAC</span>
          </span>
        </div>

        <p className="eyebrow">Administrator access</p>
        <h1 className="auth-h1">Sign in</h1>
        <p className="auth-sub">Monitoring console for organizational AI usage.</p>

        {error && (
          <p className="error-msg" style={{ marginTop: 18, marginBottom: 0 }} role="alert">
            {error}
          </p>
        )}

        <div style={{ marginTop: 24 }}>
          <label className="field">
            <span className="field-label">Username</span>
            <input value={username} onChange={(e) => setUsername(e.target.value)} autoFocus required />
          </label>

          <label className="field">
            <span className="field-label">Password</span>
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required />
          </label>
        </div>

        <button type="submit" disabled={submitting} className="btn">
          {submitting ? "Signing in…" : "Sign in"}
        </button>

        <p className="auth-foot">Authorized personnel only</p>
      </form>
    </div>
  );
}
