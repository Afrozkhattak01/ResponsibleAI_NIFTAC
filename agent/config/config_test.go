package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLoadReturnsErrorWhenFileMissing(t *testing.T) {
	dir := t.TempDir()
	_, err := Load(filepath.Join(dir, "missing.json"))
	if err == nil {
		t.Fatal("expected an error when config file does not exist, got nil")
	}
}

func TestSaveThenLoadRoundTrips(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.json")

	original := &Config{
		ServerURL:     "http://localhost:8000",
		EnrollmentKey: "dev-enrollment-key",
		PCName:        "PC-ENG-014",
		OS:            "windows",
		AgentToken:    "secret-token",
		EndpointID:    "11111111-1111-1111-1111-111111111111",
	}

	if err := original.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if *loaded != *original {
		t.Fatalf("round-tripped config mismatch:\n got  %+v\n want %+v", loaded, original)
	}
}

func TestIsEnrolledFalseWhenTokenEmpty(t *testing.T) {
	c := &Config{ServerURL: "http://localhost:8000"}
	if c.IsEnrolled() {
		t.Fatal("expected IsEnrolled() to be false when AgentToken is empty")
	}
}

func TestIsEnrolledTrueWhenTokenSet(t *testing.T) {
	c := &Config{ServerURL: "http://localhost:8000", AgentToken: "secret-token", EndpointID: "id"}
	if !c.IsEnrolled() {
		t.Fatal("expected IsEnrolled() to be true when AgentToken is set")
	}
}

func TestEnsureLocalCaptureTokenGeneratesOneWhenEmpty(t *testing.T) {
	c := &Config{ServerURL: "http://localhost:8000"}
	changed := c.EnsureLocalCaptureToken()

	if !changed {
		t.Fatal("expected EnsureLocalCaptureToken to report a change when generating a fresh token")
	}
	if len(c.LocalCaptureToken) < 20 {
		t.Fatalf("expected a substantial random token, got %q", c.LocalCaptureToken)
	}
}

func TestEnsureLocalCaptureTokenLeavesExistingTokenAlone(t *testing.T) {
	c := &Config{ServerURL: "http://localhost:8000", LocalCaptureToken: "already-set"}
	changed := c.EnsureLocalCaptureToken()

	if changed {
		t.Fatal("expected EnsureLocalCaptureToken to report no change when a token already exists")
	}
	if c.LocalCaptureToken != "already-set" {
		t.Fatalf("expected existing token to be preserved, got %q", c.LocalCaptureToken)
	}
}

func TestTokenDueIsTrueWhenNeverRotated(t *testing.T) {
	c := &Config{}
	if !c.TokenDue(24 * time.Hour) {
		t.Error("expected a zero-value TokenRotatedAt to be immediately due")
	}
}

func TestTokenDueIsFalseWhenRecentlyRotated(t *testing.T) {
	c := &Config{TokenRotatedAt: time.Now()}
	if c.TokenDue(24 * time.Hour) {
		t.Error("expected a just-rotated token not to be due yet")
	}
}

func TestTokenDueIsTrueWhenIntervalHasElapsed(t *testing.T) {
	c := &Config{TokenRotatedAt: time.Now().Add(-25 * time.Hour)}
	if !c.TokenDue(24 * time.Hour) {
		t.Error("expected a token older than the interval to be due")
	}
}

func TestSaveCreatesParentDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "agent.json")

	c := &Config{ServerURL: "http://localhost:8000"}
	if err := c.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	if _, err := Load(path); err != nil {
		t.Fatalf("expected file to be loadable after Save created parent dir: %v", err)
	}
}
