//go:build windows

package discovery

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveExecutablePathPrefersDisplayIconWhenItExists(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	_ = os.WriteFile(exe, []byte("x"), 0o644)

	got := resolveExecutablePath(dir, exe+",0")
	if got != exe {
		t.Errorf("expected DisplayIcon-resolved path %s, got %s", exe, got)
	}
}

func TestResolveExecutablePathFallsBackToInstallLocationGlob(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	_ = os.WriteFile(exe, []byte("x"), 0o644)

	got := resolveExecutablePath(dir, "")
	if got != exe {
		t.Errorf("expected InstallLocation glob to resolve %s, got %s", exe, got)
	}
}

func TestResolveExecutablePathReturnsEmptyWhenNeitherResolves(t *testing.T) {
	got := resolveExecutablePath("", "")
	if got != "" {
		t.Errorf("expected empty path when neither hint resolves, got %q", got)
	}
}

func TestResolveExecutablePathIgnoresNonExecutableDisplayIcon(t *testing.T) {
	dir := t.TempDir()
	icon := filepath.Join(dir, "app.ico")
	_ = os.WriteFile(icon, []byte("x"), 0o644)

	got := resolveExecutablePath("", icon)
	if got != "" {
		t.Errorf("expected a non-.exe DisplayIcon to be ignored, got %q", got)
	}
}
