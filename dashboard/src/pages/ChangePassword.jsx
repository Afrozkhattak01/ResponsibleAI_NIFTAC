import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { changePassword } from "../lib/api";
import BrandMark from "../components/BrandMark";

export default function ChangePassword() {
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [error, setError] = useState(null);
  const [submitting, setSubmitting] = useState(false);
  const navigate = useNavigate();

  async function handleSubmit(e) {
    e.preventDefault();
    setError(null);

    if (newPassword.length < 8) {
      setError("New password must be at least 8 characters");
      return;
    }
    if (newPassword !== confirmPassword) {
      setError("New password and confirmation do not match");
      return;
    }

    setSubmitting(true);
    try {
      await changePassword(currentPassword, newPassword);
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

        <p className="eyebrow">First sign-in</p>
        <h1 className="auth-h1">Change password</h1>
        <p className="auth-sub">
          This account is still using its initial password. Choose a new one before continuing.
        </p>

        {error && (
          <p className="error-msg" style={{ marginTop: 18, marginBottom: 0 }} role="alert">
            {error}
          </p>
        )}

        <div style={{ marginTop: 24 }}>
          <label className="field">
            <span className="field-label">Current password</span>
            <input
              type="password"
              value={currentPassword}
              onChange={(e) => setCurrentPassword(e.target.value)}
              autoFocus
              required
            />
          </label>

          <label className="field">
            <span className="field-label">New password</span>
            <input
              type="password"
              value={newPassword}
              onChange={(e) => setNewPassword(e.target.value)}
              minLength={8}
              required
            />
          </label>

          <label className="field">
            <span className="field-label">Confirm new password</span>
            <input
              type="password"
              value={confirmPassword}
              onChange={(e) => setConfirmPassword(e.target.value)}
              minLength={8}
              required
            />
          </label>
        </div>

        <button type="submit" disabled={submitting} className="btn">
          {submitting ? "Updating…" : "Update password"}
        </button>

        <p className="auth-foot">Minimum 8 characters</p>
      </form>
    </div>
  );
}
