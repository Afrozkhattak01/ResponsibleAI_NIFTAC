package discovery

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGatherEvidenceFingerprintsAppsWithResolvablePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.exe")
	if err := os.WriteFile(path, []byte("app bytes"), 0o644); err != nil {
		t.Fatalf("writing test file: %v", err)
	}

	apps := []AppInfo{{Name: "Some App", Publisher: "Some Vendor", Path: path}}
	got := GatherEvidence(apps)

	if len(got) != 1 {
		t.Fatalf("expected 1 evidence entry, got %d: %+v", len(got), got)
	}
	if got[0].Name != "Some App" || got[0].Publisher != "Some Vendor" || got[0].Path != path {
		t.Errorf("unexpected evidence: %+v", got[0])
	}
	if got[0].Fingerprint == "" {
		t.Error("expected a non-empty fingerprint")
	}
}

func TestGatherEvidenceSkipsAppsWithoutPath(t *testing.T) {
	apps := []AppInfo{{Name: "No Path App"}}
	got := GatherEvidence(apps)

	if len(got) != 0 {
		t.Fatalf("expected apps without a Path to be skipped, got %+v", got)
	}
}

func TestGatherEvidenceSkipsAppsWithUnreadablePath(t *testing.T) {
	apps := []AppInfo{{Name: "Ghost App", Path: filepath.Join(t.TempDir(), "missing.exe")}}
	got := GatherEvidence(apps)

	if len(got) != 0 {
		t.Fatalf("expected an app whose path can't be read to be skipped, got %+v", got)
	}
}
