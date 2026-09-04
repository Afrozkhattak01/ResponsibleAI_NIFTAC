//go:build windows

package discovery

import (
	"os"
	"testing"
)

func TestWindowsEnumeratorProcessesIncludesSelf(t *testing.T) {
	e := NewEnumerator()

	procs, err := e.Processes()
	if err != nil {
		t.Fatalf("Processes failed: %v", err)
	}
	if len(procs) == 0 {
		t.Fatal("expected at least one running process, got none")
	}

	selfPID := os.Getpid()
	found := false
	for _, p := range procs {
		if p.PID == selfPID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected the test process itself (PID %d) to appear in Processes(); got %d processes", selfPID, len(procs))
	}
}

func TestWindowsEnumeratorInstalledAppsSucceeds(t *testing.T) {
	e := NewEnumerator()

	apps, err := e.InstalledApps()
	if err != nil {
		t.Fatalf("InstalledApps failed: %v", err)
	}
	// Not asserting a minimum count: a stripped-down CI/container image may
	// legitimately have zero entries under the Uninstall registry keys.
	for _, a := range apps {
		if a.Name == "" {
			t.Error("InstalledApps returned an entry with an empty Name")
		}
	}
}
