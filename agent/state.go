package main

import (
	"sync"

	"ai-usage-monitor/agent/discovery"
	"ai-usage-monitor/agent/gazetteer"
	"ai-usage-monitor/agent/pii"
)

// liveState holds what the capture API needs to read on every request:
// the AI tools Module 1 currently confirms are present (the FR2.1 scoping
// guard) plus their fingerprints (so a flagged local_ai event can be
// reported against a specific catalog entry), the latest synced gazetteer,
// and the compiled structured ID pattern matcher. All of it is refreshed
// each tick and read concurrently from capture requests, hence the mutex.
type liveState struct {
	mu               sync.RWMutex
	tools            map[string]bool
	toolFingerprints map[string]string // AI product name -> fingerprint
	gaz              []gazetteer.Entry
	structuredID     *pii.StructuredIDMatcher
	monitoring       MonitoringConfig
}

// MonitoringConfig mirrors the backend's EffectiveConfig (GET
// /api/v1/agent/config): the Configuration page toggles resolved for this
// endpoint.
type MonitoringConfig struct {
	WebExtensionEnabled         bool   `json:"web_extension_enabled"`
	DesktopDiscoveryEnabled     bool   `json:"desktop_discovery_enabled"`
	DesktopPiiMonitoringEnabled bool   `json:"desktop_pii_monitoring_enabled"`
	Source                      string `json:"source"`
}

// defaultMonitoring matches the server's system default (everything on),
// used until the first successful config pull so a fresh or offline agent
// keeps monitoring rather than silently doing nothing.
var defaultMonitoring = MonitoringConfig{
	WebExtensionEnabled: true, DesktopDiscoveryEnabled: true, DesktopPiiMonitoringEnabled: true, Source: "system-default",
}

func newLiveState() *liveState {
	return &liveState{tools: map[string]bool{}, toolFingerprints: map[string]string{}, monitoring: defaultMonitoring}
}

func (s *liveState) setMonitoring(m MonitoringConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.monitoring = m
}

// CaptureEnabled reports whether prompt monitoring is on for a capture engine.
func (s *liveState) CaptureEnabled(engine string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch engine {
	case "browser":
		return s.monitoring.WebExtensionEnabled
	case "local_ai":
		return s.monitoring.DesktopPiiMonitoringEnabled
	}
	return false
}

func (s *liveState) DiscoveryEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.monitoring.DesktopDiscoveryEnabled
}

func (s *liveState) AllowedTools() map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tools
}

// FingerprintForTool returns the fingerprint behind an AI product name
// currently confirmed present, or "" if name isn't a known AI product —
// callers must treat that as "no fingerprint available", not an error.
func (s *liveState) FingerprintForTool(name string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.toolFingerprints[name]
}

func (s *liveState) Entries() []gazetteer.Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.gaz
}

// setFromCache rebuilds the live "confirmed AI tools" set and its
// name->fingerprint index from the latest discovery classification cache.
func (s *liveState) setFromCache(cache discovery.Cache) {
	tools := make(map[string]bool, len(cache))
	fingerprints := make(map[string]string, len(cache))
	for fingerprint, entry := range cache {
		if entry.IsAIProduct && entry.ProductNameGuess != "" {
			tools[entry.ProductNameGuess] = true
			fingerprints[entry.ProductNameGuess] = fingerprint
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = tools
	s.toolFingerprints = fingerprints
}

func (s *liveState) setGazetteer(entries []gazetteer.Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gaz = entries
}

func (s *liveState) StructuredIDMatcher() *pii.StructuredIDMatcher {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.structuredID
}

func (s *liveState) setStructuredIDMatcher(m *pii.StructuredIDMatcher) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.structuredID = m
}
