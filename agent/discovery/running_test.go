package discovery

import (
	"path/filepath"
	"testing"
)

func TestRunningAppsKeepsOnlyUnaccountedExecutables(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "pc")
	sys := filepath.Join(root, "Windows")
	installedExe := filepath.Join(root, "Programs", "Code", "Code.exe")
	portable := filepath.Join(root, "Users", "a", "Downloads", "lmstudio", "LM Studio.exe")

	procs := []ProcessInfo{
		{Name: "svchost.exe", Path: filepath.Join(sys, "System32", "svchost.exe")},
		{Name: "Code.exe", Path: installedExe},
		{Name: "Code Helper.exe", Path: filepath.Join(root, "Programs", "Code", "resources", "helper.exe")},
		{Name: "LM Studio.exe", Path: portable},
		{Name: "LM Studio.exe", Path: portable}, // second instance
		{Name: "System", Path: ""},              // path not readable
		{Name: "ollama.exe", Path: filepath.Join(root, "tools", "ollama.exe")},
	}
	installed := []AppInfo{{Name: "Visual Studio Code", Path: installedExe}}
	versions := func(path string) (string, string) {
		if path == portable {
			return "LM Studio", "Element Labs"
		}
		return "", ""
	}

	got := RunningApps(procs, installed, sys, versions)

	if len(got) != 2 {
		t.Fatalf("expected the portable LM Studio and ollama.exe only, got %+v", got)
	}
	if got[0].Name != "ollama" || got[0].Publisher != "" {
		t.Errorf("expected a name from the file name when there's no version info, got %+v", got[0])
	}
	if got[1].Name != "LM Studio" || got[1].Publisher != "Element Labs" || got[1].Path != portable {
		t.Errorf("expected version-info name and publisher, got %+v", got[1])
	}
}

func TestIsUserHiveSID(t *testing.T) {
	cases := map[string]bool{
		"S-1-5-21-1111-2222-3333-1001":         true,
		"S-1-5-21-1111-2222-3333-1001_Classes": false,
		"S-1-5-18":                             false,
		".DEFAULT":                             false,
		"S-1-5-19":                             false,
	}
	for name, want := range cases {
		if got := IsUserHiveSID(name); got != want {
			t.Errorf("IsUserHiveSID(%q) = %v, want %v", name, got, want)
		}
	}
}
