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
			Path: processImagePath(entry.ProcessID),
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

// processImagePath returns a process's full executable path, or "" when
// the process can't be opened (protected processes, or other users'
// processes when the agent isn't running as LocalSystem).
func processImagePath(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// FileVersionInfo reads ProductName and CompanyName from an executable's
// version resource, using its first declared language. Either is "" when
// absent. It is a VersionInfoFunc for RunningApps.
func FileVersionInfo(path string) (product, company string) {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return "", ""
	}
	data := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&data[0])); err != nil {
		return "", ""
	}

	var translation unsafe.Pointer
	var translationLen uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&data[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&translation), &translationLen); err != nil || translationLen < 4 {
		return "", ""
	}
	lang := *(*uint16)(translation)
	codepage := *(*uint16)(unsafe.Add(translation, 2))
	prefix := fmt.Sprintf(`\StringFileInfo\%04x%04x\`, lang, codepage)

	read := func(field string) string {
		var value unsafe.Pointer
		var valueLen uint32
		if err := windows.VerQueryValue(unsafe.Pointer(&data[0]), prefix+field, unsafe.Pointer(&value), &valueLen); err != nil || valueLen == 0 {
			return ""
		}
		return windows.UTF16PtrToString((*uint16)(value))
	}
	return read("ProductName"), read("CompanyName")
}

type uninstallRoot struct {
	root registry.Key
	path string
}

const uninstallSubkey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

// uninstallKeyRoots are the standard locations Windows installers register
// an uninstall entry (and therefore a DisplayName) under: 64-bit apps,
// 32-bit apps on a 64-bit OS, and per-user installs.
var uninstallKeyRoots = []uninstallRoot{
	{registry.LOCAL_MACHINE, uninstallSubkey},
	{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	{registry.CURRENT_USER, uninstallSubkey},
}

// loadedUserHives returns the per-user uninstall keys of every user whose
// profile is loaded (anyone signed in). Under LocalSystem, CURRENT_USER is
// the system account's own hive, so this is the only way to see per-user
// installs such as Kiro or a user-scope VS Code. A non-elevated console run
// can only open its own hive, which CURRENT_USER already covers; the rest
// fail to open and are skipped.
func loadedUserHives() []uninstallRoot {
	users, err := registry.OpenKey(registry.USERS, "", registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer users.Close()
	names, err := users.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	var roots []uninstallRoot
	for _, sid := range names {
		if IsUserHiveSID(sid) {
			roots = append(roots, uninstallRoot{registry.USERS, sid + `\` + uninstallSubkey})
		}
	}
	return roots
}

func (WindowsEnumerator) InstalledApps() ([]AppInfo, error) {
	var apps []AppInfo
	seen := map[string]bool{}

	for _, root := range append(append([]uninstallRoot(nil), uninstallKeyRoots...), loadedUserHives()...) {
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
