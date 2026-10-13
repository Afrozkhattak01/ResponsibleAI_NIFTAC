package main

import (
	"testing"

	"ai-usage-monitor/agent/discovery"
	"ai-usage-monitor/agent/gazetteer"
)

func TestLiveStateStartsEmpty(t *testing.T) {
	s := newLiveState()

	if len(s.AllowedTools()) != 0 {
		t.Errorf("expected no allowed tools initially, got %v", s.AllowedTools())
	}
	if len(s.Entries()) != 0 {
		t.Errorf("expected no gazetteer entries initially, got %v", s.Entries())
	}
}

func TestLiveStateSetFromCacheIsReadableViaAllowedTools(t *testing.T) {
	s := newLiveState()

	s.setFromCache(discovery.Cache{
		"fp-ollama": {IsAIProduct: true, ProductNameGuess: "Ollama"},
		"fp-claude": {IsAIProduct: true, ProductNameGuess: "Claude"},
	})

	tools := s.AllowedTools()
	if !tools["Ollama"] || !tools["Claude"] || len(tools) != 2 {
		t.Errorf("unexpected allowed tools: %v", tools)
	}
}

func TestLiveStateSetFromCacheExcludesNonAIEntries(t *testing.T) {
	s := newLiveState()

	s.setFromCache(discovery.Cache{
		"fp-notepad": {IsAIProduct: false, ProductNameGuess: "Notepad++"},
		"fp-ollama":  {IsAIProduct: true, ProductNameGuess: "Ollama"},
	})

	tools := s.AllowedTools()
	if tools["Notepad++"] {
		t.Error("expected a non-AI-product cache entry not to appear in AllowedTools")
	}
	if !tools["Ollama"] {
		t.Error("expected the AI-product entry to appear in AllowedTools")
	}
}

func TestLiveStateSetFromCacheReplacesPreviousSet(t *testing.T) {
	s := newLiveState()
	s.setFromCache(discovery.Cache{"fp-ollama": {IsAIProduct: true, ProductNameGuess: "Ollama"}})

	s.setFromCache(discovery.Cache{"fp-claude": {IsAIProduct: true, ProductNameGuess: "Claude"}})

	tools := s.AllowedTools()
	if tools["Ollama"] {
		t.Error("expected the stale tool to be gone after a replacement setFromCache call")
	}
	if !tools["Claude"] {
		t.Error("expected the new tool to be present")
	}
}

func TestLiveStateFingerprintForToolReturnsFingerprint(t *testing.T) {
	s := newLiveState()
	s.setFromCache(discovery.Cache{"fp-ollama-123": {IsAIProduct: true, ProductNameGuess: "Ollama"}})

	if got := s.FingerprintForTool("Ollama"); got != "fp-ollama-123" {
		t.Errorf("expected fingerprint fp-ollama-123, got %q", got)
	}
}

func TestLiveStateFingerprintForToolReturnsEmptyForUnknownTool(t *testing.T) {
	s := newLiveState()

	if got := s.FingerprintForTool("Unknown"); got != "" {
		t.Errorf("expected empty fingerprint for an unknown tool, got %q", got)
	}
}

func TestLiveStateSetGazetteerIsReadableViaEntries(t *testing.T) {
	s := newLiveState()

	s.setGazetteer([]gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}})

	entries := s.Entries()
	if len(entries) != 1 || entries[0].Value != "Jane Doe" {
		t.Errorf("unexpected entries: %+v", entries)
	}
}

func TestLiveStateMonitoringDefaultsToEnabled(t *testing.T) {
	s := newLiveState()
	if !s.CaptureEnabled("browser") || !s.CaptureEnabled("local_ai") || !s.DiscoveryEnabled() {
		t.Fatal("expected all monitoring enabled before the first config pull")
	}
}

func TestLiveStateSetMonitoringGatesEachEngine(t *testing.T) {
	s := newLiveState()
	s.setMonitoring(MonitoringConfig{WebExtensionEnabled: false, DesktopDiscoveryEnabled: false, DesktopPiiMonitoringEnabled: true})

	if s.CaptureEnabled("browser") {
		t.Error("expected browser capture disabled")
	}
	if !s.CaptureEnabled("local_ai") {
		t.Error("expected local_ai capture enabled")
	}
	if s.DiscoveryEnabled() {
		t.Error("expected discovery disabled")
	}
}
