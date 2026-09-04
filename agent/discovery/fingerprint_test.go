package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestFingerprintMatchesKnownSHA256(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.exe")
	content := []byte("pretend this is an executable")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("writing test file: %v", err)
	}

	want := sha256.Sum256(content)
	wantHex := hex.EncodeToString(want[:])

	got, err := Fingerprint(path)
	if err != nil {
		t.Fatalf("Fingerprint failed: %v", err)
	}
	if got != wantHex {
		t.Errorf("expected fingerprint %s, got %s", wantHex, got)
	}
}

func TestFingerprintIsStableAcrossCalls(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.exe")
	if err := os.WriteFile(path, []byte("same bytes"), 0o644); err != nil {
		t.Fatalf("writing test file: %v", err)
	}

	first, err := Fingerprint(path)
	if err != nil {
		t.Fatalf("Fingerprint failed: %v", err)
	}
	second, err := Fingerprint(path)
	if err != nil {
		t.Fatalf("Fingerprint failed: %v", err)
	}
	if first != second {
		t.Errorf("expected stable fingerprint, got %s then %s", first, second)
	}
}

func TestFingerprintDiffersForDifferentContent(t *testing.T) {
	dir := t.TempDir()
	pathA := filepath.Join(dir, "a.exe")
	pathB := filepath.Join(dir, "b.exe")
	_ = os.WriteFile(pathA, []byte("content A"), 0o644)
	_ = os.WriteFile(pathB, []byte("content B"), 0o644)

	fpA, err := Fingerprint(pathA)
	if err != nil {
		t.Fatalf("Fingerprint(A) failed: %v", err)
	}
	fpB, err := Fingerprint(pathB)
	if err != nil {
		t.Fatalf("Fingerprint(B) failed: %v", err)
	}
	if fpA == fpB {
		t.Error("expected different content to produce different fingerprints")
	}
}

func TestFingerprintReturnsErrorForMissingFile(t *testing.T) {
	_, err := Fingerprint(filepath.Join(t.TempDir(), "does-not-exist.exe"))
	if err == nil {
		t.Fatal("expected an error for a missing file, got nil")
	}
}
