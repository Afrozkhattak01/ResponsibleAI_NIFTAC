// Package discovery implements Module 1 (System Discovery): enumerating
// running processes and installed applications, then classifying installed
// apps as AI products or not via evidence-based fingerprinting and local-LLM
// zero-shot classification (SRS §2.2b "genius discovery") rather than
// matching against a fixed signature list — the fleet's set of known AI
// products is discovered and self-built over time, not hardcoded.
package discovery

// ProcessInfo describes one running process, as returned by an OS-specific
// Enumerator implementation.
type ProcessInfo struct {
	Name string
	PID  int
	// Path is the full executable path, when the process can be opened for
	// querying ("" otherwise, e.g. protected system processes).
	Path string
}

// AppInfo describes one installed application, as returned by an
// OS-specific Enumerator implementation.
type AppInfo struct {
	Name string
	// Path is the resolved main executable path, when the OS's install
	// registry exposes one — the input to Fingerprint. Apps without a
	// resolvable Path are skipped by GatherEvidence rather than fingerprinted
	// some other, less honest way.
	Path string
	// Publisher is the installer-reported vendor/publisher name, when
	// available — extra evidence for Classify.
	Publisher string
}

// Enumerator is the seam between the OS-independent scanning logic in this
// package and OS-specific instrumentation (Toolhelp32Snapshot + registry
// Uninstall keys on Windows today; ESF on macOS and auditd/eBPF on Linux
// later). Each OS gets its own build-tagged file implementing this
// interface, so this package never needs to change to support a new
// platform.
type Enumerator interface {
	Processes() ([]ProcessInfo, error)
	InstalledApps() ([]AppInfo, error)
}
