package coverage

import (
	"reflect"
	"testing"
	"time"
)

func boolPtr(b bool) *bool { return &b }

func TestBuildReportsPingStatesAndUnseenInstalledBrowsers(t *testing.T) {
	now := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	pings := []Ping{
		{Browser: "Chrome", ExtensionVersion: "0.2.0", State: StateActive, IncognitoAllowed: boolPtr(false), At: now.Add(-5 * time.Minute)},
		{Browser: "Edge", ExtensionVersion: "0.2.0", State: StateNoToken, At: now.Add(-10 * time.Minute)},
	}

	got := Build(pings, []string{"Chrome", "Firefox"}, now, 45*time.Minute)

	if len(got) != 3 {
		t.Fatalf("expected Chrome, Edge and Firefox, got %+v", got)
	}
	if got[0].BrowserName != "Chrome" || got[0].CoverageState != StateActive || !got[0].PrivateModeGap || got[0].ExtensionVersion != "0.2.0" {
		t.Errorf("unexpected Chrome row: %+v", got[0])
	}
	if got[1].BrowserName != "Edge" || got[1].CoverageState != StateNoToken || got[1].PrivateModeGap {
		t.Errorf("unexpected Edge row: %+v", got[1])
	}
	if got[2].BrowserName != "Firefox" || got[2].CoverageState != StateNotSeen || got[2].LastSeen != nil {
		t.Errorf("expected Firefox installed but never seen, got %+v", got[2])
	}
}

func TestBuildMarksStalePingsNotSeen(t *testing.T) {
	now := time.Now()
	got := Build([]Ping{{Browser: "Chrome", State: StateActive, At: now.Add(-2 * time.Hour)}}, nil, now, 45*time.Minute)
	if got[0].CoverageState != StateNotSeen || got[0].LastSeen == nil {
		t.Fatalf("expected a stale ping to read as not seen with its last check-in kept, got %+v", got[0])
	}
}

func TestTrackerKeepsLatestPingPerBrowser(t *testing.T) {
	tr := NewTracker()
	tr.Record(Ping{Browser: "Chrome", State: StateNoToken})
	tr.Record(Ping{Browser: "Chrome", State: StateActive})
	tr.Record(Ping{Browser: "Edge", State: StateActive})

	pings := tr.Pings()
	if len(pings) != 2 {
		t.Fatalf("expected one ping per browser, got %+v", pings)
	}
	for _, p := range pings {
		if p.Browser == "Chrome" && p.State != StateActive {
			t.Errorf("expected Chrome's latest state, got %+v", p)
		}
	}
}

func TestNormalizeBrowserLimitsNamesToKnownSet(t *testing.T) {
	cases := map[string]string{"chrome": "Chrome", " Edge ": "Edge", "Firefox": "Firefox", "<script>": "Other", "": "Other"}
	for in, want := range cases {
		if got := NormalizeBrowser(in); got != want {
			t.Errorf("NormalizeBrowser(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInstalledBrowsersIgnoresComponentsAndDuplicates(t *testing.T) {
	apps := []string{
		"Google Chrome", "Microsoft Edge", "Microsoft Edge WebView2 Runtime", "Microsoft Edge Update",
		"Mozilla Firefox (x64 en-US)", "Mozilla Maintenance Service", "Git", "Google Chrome",
	}
	got := InstalledBrowsers(apps)
	if want := []string{"Chrome", "Edge", "Firefox"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("InstalledBrowsers = %v, want %v", got, want)
	}
}
