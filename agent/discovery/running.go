package discovery

import (
	"path/filepath"
	"sort"
	"strings"
)

// VersionInfoFunc reads an executable's embedded product and company names
// (its Windows version resource). Either may be empty.
type VersionInfoFunc func(path string) (product, company string)

// RunningApps turns running processes into extra discovery candidates: the
// executables that no installed application accounts for. That is how a
// portable AI tool (an unzipped LM Studio, a downloaded ollama.exe, an AI
// CLI run from a project folder) gets classified even though it never
// registered an uninstall entry.
//
// Skipped: processes whose path is unknown (other users' processes when not
// running as SYSTEM), anything under the Windows directory, and any
// executable inside an installed application's folder (its helpers and
// updaters are covered by that application's own classification).
func RunningApps(procs []ProcessInfo, installed []AppInfo, systemRoot string, versionInfo VersionInfoFunc) []AppInfo {
	var installedDirs []string
	for _, app := range installed {
		if app.Path != "" {
			installedDirs = append(installedDirs, withSep(filepath.Dir(app.Path)))
		}
	}
	systemDir := ""
	if systemRoot != "" {
		systemDir = withSep(systemRoot)
	}

	seen := map[string]bool{}
	var out []AppInfo
	for _, p := range procs {
		if p.Path == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(p.Path))
		if seen[key] {
			continue
		}
		seen[key] = true
		if systemDir != "" && strings.HasPrefix(key, systemDir) {
			continue
		}
		if underAny(key, installedDirs) {
			continue
		}

		name, publisher := "", ""
		if versionInfo != nil {
			name, publisher = versionInfo(p.Path)
		}
		if strings.TrimSpace(name) == "" {
			name = strings.TrimSuffix(filepath.Base(p.Path), filepath.Ext(p.Path))
		}
		out = append(out, AppInfo{Name: strings.TrimSpace(name), Path: p.Path, Publisher: strings.TrimSpace(publisher)})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path) })
	return out
}

// IsUserHiveSID reports whether a HKEY_USERS subkey is a real user's loaded
// profile hive (S-1-5-21-…) rather than a service account (S-1-5-18/19/20),
// .DEFAULT, or a user's *_Classes hive.
func IsUserHiveSID(name string) bool {
	return strings.HasPrefix(name, "S-1-5-21-") && !strings.HasSuffix(name, "_Classes")
}

func withSep(dir string) string {
	d := strings.ToLower(filepath.Clean(dir))
	if !strings.HasSuffix(d, string(filepath.Separator)) {
		d += string(filepath.Separator)
	}
	return d
}

func underAny(path string, dirs []string) bool {
	for _, d := range dirs {
		if strings.HasPrefix(path, d) {
			return true
		}
	}
	return false
}
