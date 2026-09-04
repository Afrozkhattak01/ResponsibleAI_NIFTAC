package discovery

import (
	"path/filepath"
	"testing"
)

func TestLoadCacheReturnsEmptyCacheWhenFileMissing(t *testing.T) {
	c, err := LoadCache(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("expected no error for a missing cache file, got %v", err)
	}
	if len(c) != 0 {
		t.Fatalf("expected an empty cache, got %+v", c)
	}
}

func TestCacheSaveThenLoadRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "classifications.json")
	original := Cache{
		"abc123": {IsAIProduct: true, Category: "llm_chat", ProductNameGuess: "ChatGPT", Confidence: "high"},
		"def456": {IsAIProduct: false},
	}

	if err := original.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache failed: %v", err)
	}
	if len(loaded) != 2 || loaded["abc123"] != original["abc123"] || loaded["def456"] != original["def456"] {
		t.Fatalf("round-tripped cache mismatch:\n got  %+v\n want %+v", loaded, original)
	}
}

func TestCacheSaveCreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "classifications.json")
	c := Cache{"abc123": {IsAIProduct: true}}

	if err := c.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if _, err := LoadCache(path); err != nil {
		t.Fatalf("expected file to be loadable after Save created parent dir: %v", err)
	}
}
