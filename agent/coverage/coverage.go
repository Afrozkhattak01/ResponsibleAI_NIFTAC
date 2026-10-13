// Package coverage tracks whether the browser extension is working in each
// browser on this endpoint, so the dashboard can tell a silent extension
// apart from a user who simply sent nothing sensitive.
//
// The extension pings the agent's local API at startup and every 15
// minutes (browser-extension/background.js). Each ping says which browser
// it runs in and carries the capture token if the extension has one; the
// agent turns the latest ping per browser, plus the browsers installed on
// the PC, into the report it sends to POST /browser-coverage/sync.
package coverage

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// Coverage states, matching the backend's CoverageState.
const (
	StateActive        = "active"         // pinging with the right capture token
	StateNoToken       = "no_token"       // pinging, but has no token to send prompts with
	StateTokenRejected = "token_rejected" // pinging with a token this agent doesn't accept
	StateNotSeen       = "not_seen"       // installed, but no recent ping (extension missing or disabled)
)

// Ping is one extension check-in.
type Ping struct {
	Browser          string
	ExtensionVersion string
	State            string
	// IncognitoAllowed is nil when the extension couldn't tell.
	IncognitoAllowed *bool
	At               time.Time
}

// Tracker keeps the latest ping per browser. It is written by the capture
// API's request handlers and read by the agent's tick, hence the mutex.
type Tracker struct {
	mu    sync.Mutex
	pings map[string]Ping
}

func NewTracker() *Tracker {
	return &Tracker{pings: map[string]Ping{}}
}

func (t *Tracker) Record(p Ping) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pings[p.Browser] = p
}

func (t *Tracker) Pings() []Ping {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Ping, 0, len(t.pings))
	for _, p := range t.pings {
		out = append(out, p)
	}
	return out
}

// Report is one row of the backend's BrowserCoverageSyncRequest.
type Report struct {
	BrowserName      string     `json:"browser_name"`
	CoverageState    string     `json:"coverage_state"`
	PrivateModeGap   bool       `json:"private_mode_gap"`
	ExtensionVersion string     `json:"extension_version,omitempty"`
	LastSeen         *time.Time `json:"last_seen,omitempty"`
}

// Build combines the latest pings with the installed browsers. A ping older
// than staleAfter counts as not seen: the extension was removed, disabled or
// the browser hasn't run since. An installed browser that never pinged is
// not seen either.
func Build(pings []Ping, installed []string, now time.Time, staleAfter time.Duration) []Report {
	byName := map[string]Report{}
	for _, p := range pings {
		at := p.At
		r := Report{
			BrowserName:      p.Browser,
			CoverageState:    p.State,
			PrivateModeGap:   p.IncognitoAllowed != nil && !*p.IncognitoAllowed,
			ExtensionVersion: p.ExtensionVersion,
			LastSeen:         &at,
		}
		if now.Sub(p.At) > staleAfter {
			r.CoverageState = StateNotSeen
		}
		byName[p.Browser] = r
	}
	for _, name := range installed {
		if _, ok := byName[name]; !ok {
			byName[name] = Report{BrowserName: name, CoverageState: StateNotSeen}
		}
	}

	reports := make([]Report, 0, len(byName))
	for _, r := range byName {
		reports = append(reports, r)
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].BrowserName < reports[j].BrowserName })
	return reports
}

// knownBrowsers are the names the extension may report and the dashboard
// shows. Anything else is reported as "Other", so a local process can't
// fill the report with invented browsers.
var knownBrowsers = []string{"Chrome", "Edge", "Firefox", "Brave", "Opera", "Vivaldi", "Chromium"}

// NormalizeBrowser maps an extension-reported browser name onto knownBrowsers.
func NormalizeBrowser(name string) string {
	for _, b := range knownBrowsers {
		if strings.EqualFold(strings.TrimSpace(name), b) {
			return b
		}
	}
	return "Other"
}

// installedBrowserNames maps installer display names to browser names.
var installedBrowserNames = []struct{ match, name string }{
	{"Google Chrome", "Chrome"},
	{"Microsoft Edge", "Edge"},
	{"Mozilla Firefox", "Firefox"},
	{"Brave", "Brave"},
	{"Opera", "Opera"},
	{"Vivaldi", "Vivaldi"},
}

// InstalledBrowsers picks the browsers out of installed application display
// names, ignoring components that share a vendor prefix ("Microsoft Edge
// WebView2 Runtime", "Microsoft Edge Update").
func InstalledBrowsers(appNames []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, app := range appNames {
		if strings.Contains(app, "WebView") || strings.Contains(app, "Update") {
			continue
		}
		for _, b := range installedBrowserNames {
			if strings.HasPrefix(app, b.match) && !seen[b.name] {
				seen[b.name] = true
				out = append(out, b.name)
			}
		}
	}
	sort.Strings(out)
	return out
}
