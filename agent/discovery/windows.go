//go:build windows

package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// WindowsEnumerator implements Enumerator using official, documented Win32
// instrumentation: CreateToolhelp32Snapshot for running processes, and the
// registry's Uninstall keys for installed-application inventory. This is
// deliberately not WMI's Win32_Product, which is documented to be slow and
// to trigger MSI self-repair as a side effect — a bad fit for a periodic
// polling loop (SRS §2.2a names WMI generically; this is the same class of
// official instrumentation, chosen for the polling use case).
type WindowsEnumerator struct{}

func NewEnumerator() Enumerator {
	return WindowsEnumerator{}
}

func (WindowsEnumerator) Processes() ([]ProcessInfo, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("creating process snapshot: %w", err)
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))

	if err := windows.Process32First(snapshot, &entry); err != nil {
		return nil, fmt.Errorf("Process32First: %w", err)
	}

	var procs []ProcessInfo
	for {
		procs = append(procs, ProcessInfo{
			Name: windows.UTF16ToString(entry.ExeFile[:]),
			PID:  int(entry.ProcessID),
		})

		if err := windows.Process32Next(snapshot, &entry); err != nil {
			if err == windows.ERROR_NO_MORE_FILES {
				break
			}
			return nil, fmt.Errorf("Process32Next: %w", err)
		}
	}
	return procs, nil
}

// uninstallKeyRoots are the standard locations Windows installers register
// an uninstall entry (and therefore a DisplayName) under: 64-bit apps,
// 32-bit apps on a 64-bit OS, and per-user installs.
var uninstallKeyRoots = []struct {
	root registry.Key
	path string
}{
	{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
	{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
}

func (WindowsEnumerator) InstalledApps() ([]AppInfo, error) {
	var apps []AppInfo
	seen := map[string]bool{}

	for _, root := range uninstallKeyRoots {
		entries, err := readUninstallEntries(root.root, root.path)
		if err != nil {
			continue // key may legitimately not exist on this machine (e.g. no 32-bit apps)
		}
		for _, e := range entries {
			if e.Name != "" && !seen[e.Name] {
				seen[e.Name] = true
				apps = append(apps, e)
			}
		}
	}

	return apps, nil
}

// readUninstallEntries reads DisplayName/Publisher/an executable path for
// each subkey under an Uninstall registry root. The path is resolved from
// InstallLocation (a directory) by picking its most plausible .exe, falling
// back to DisplayIcon (often the main exe directly, sometimes
// "path.exe,0") when InstallLocation isn't present — Windows installers are
// inconsistent about which of these they populate. When neither yields a
// file that actually exists, Path is left empty and this app is later
// skipped by GatherEvidence rather than fingerprinted some other way.
func readUninstallEntries(root registry.Key, path string) ([]AppInfo, error) {
	key, err := registry.OpenKey(root, path, registry.READ)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	defer key.Close()

	subkeyNames, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil, fmt.Errorf("reading subkeys of %s: %w", path, err)
	}

	var apps []AppInfo
	for _, sub := range subkeyNames {
		entry, err := registry.OpenKey(key, sub, registry.READ)
		if err != nil {
			continue
		}
		displayName, _, err := entry.GetStringValue("DisplayName")
		if err != nil {
			entry.Close()
			continue // most subkeys without a DisplayName are patches/components, not user-facing apps
		}
		publisher, _, _ := entry.GetStringValue("Publisher")
		installLocation, _, _ := entry.GetStringValue("InstallLocation")
		displayIcon, _, _ := entry.GetStringValue("DisplayIcon")
		entry.Close()

		apps = append(apps, AppInfo{
			Name:      displayName,
			Publisher: publisher,
			Path:      resolveExecutablePath(installLocation, displayIcon),
		})
	}
	return apps, nil
}

// resolveExecutablePath picks the most likely main executable for an
// installed app from the two registry hints installers commonly provide.
// It returns "" when neither hint resolves to a file that exists on disk.
func resolveExecutablePath(installLocation, displayIcon string) string {
	if displayIcon != "" {
		// DisplayIcon is sometimes "C:\...\app.exe,0" (an icon-index suffix).
		iconPath := displayIcon
		if idx := strings.LastIndex(displayIcon, ","); idx != -1 {
			iconPath = displayIcon[:idx]
		}
		if strings.EqualFold(filepath.Ext(iconPath), ".exe") {
			if info, err := os.Stat(iconPath); err == nil && !info.IsDir() {
				return iconPath
			}
		}
	}

	if installLocation != "" {
		matches, err := filepath.Glob(filepath.Join(installLocation, "*.exe"))
		if err == nil && len(matches) > 0 {
			return matches[0]
		}
	}

	return ""
}
