// Package config manages the endpoint agent's local persisted state:
// server address, enrollment key, and the bearer token/endpoint ID
// received back after first-run registration.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Config struct {
	ServerURL     string `json:"server_url"`
	EnrollmentKey string `json:"enrollment_key"`
	PCName        string `json:"pc_name"`
	OS            string `json:"os"`
	AgentToken    string `json:"agent_token"`
	EndpointID    string `json:"endpoint_id"`
	// DepartmentID is optional (AD/HRIS sync isn't wired up yet): when set
	// from the AGENT_DEPARTMENT_ID environment variable at first-run
	// enrollment, it's sent to the server so the endpoint starts out
	// assigned rather than needing a manual dashboard fix-up.
	DepartmentID string `json:"department_id,omitempty"`
	// LocalCaptureToken authenticates callers of the agent's localhost
	// Capture API (Security Gate Checklist: "must require a shared
	// secret/token, not just be an open localhost port — any other local
	// process could otherwise call it"). Generated once, distributed to
	// the browser extension via Chrome managed storage policy.
	LocalCaptureToken string `json:"local_capture_token"`
	// SigningPublicKey is the server's base64 Ed25519 public key, pinned
	// (trust-on-first-use) from the register response — used to verify
	// gazetteer/pull's signature on every subsequent sync (Security Gate
	// Checklist: "signed/verified gazetteer/catalog updates").
	SigningPublicKey string `json:"signing_public_key,omitempty"`
	// TokenRotatedAt is when AgentToken was last (re)issued — either at
	// enrollment or by a rotation (TRD "signed rotating token auth").
	// Zero value means "never rotated since this field was introduced /
	// since enrollment," which correctly triggers an immediate rotation on
	// the next check rather than waiting a full interval.
	TokenRotatedAt time.Time `json:"token_rotated_at,omitempty"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file %s: %w", path, err)
	}

	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parsing config file %s: %w", path, err)
	}
	return &c, nil
}

func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("writing config file %s: %w", path, err)
	}
	return nil
}

func (c *Config) IsEnrolled() bool {
	return c.AgentToken != ""
}

// EnsureLocalCaptureToken generates a random local capture token if one
// isn't already set, and reports whether it changed the config (so the
// caller knows whether a Save is needed).
func (c *Config) EnsureLocalCaptureToken() bool {
	if c.LocalCaptureToken != "" {
		return false
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("generating local capture token: %v", err)) // crypto/rand failing is not recoverable
	}
	c.LocalCaptureToken = base64.RawURLEncoding.EncodeToString(buf)
	return true
}

// TokenDue reports whether AgentToken is old enough to rotate.
func (c *Config) TokenDue(interval time.Duration) bool {
	return time.Since(c.TokenRotatedAt) >= interval
}
