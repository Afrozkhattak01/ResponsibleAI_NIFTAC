package discovery

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// CacheEntry is one fingerprint's previously-established classification,
// persisted locally so a repeat discovery tick doesn't re-run a local LLM
// classification (and a redundant /catalog/classify call) for every
// already-known app on this endpoint — only genuinely new fingerprints pay
// that cost.
type CacheEntry struct {
	IsAIProduct      bool   `json:"is_ai_product"`
	Category         string `json:"category,omitempty"`
	ProductNameGuess string `json:"product_name_guess,omitempty"`
	Confidence       string `json:"confidence,omitempty"`
}

// Cache maps a fingerprint to its established classification.
type Cache map[string]CacheEntry

// LoadCache reads a persisted Cache from path. A missing file is not an
// error — it means no fingerprint has been classified on this endpoint yet
// — and returns an empty Cache.
func LoadCache(path string) (Cache, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Cache{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading classification cache %s: %w", path, err)
	}

	var c Cache
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parsing classification cache %s: %w", path, err)
	}
	return c, nil
}

// Save persists the cache to path, creating its parent directory if needed.
func (c Cache) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating classification cache directory: %w", err)
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding classification cache: %w", err)
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("writing classification cache %s: %w", path, err)
	}
	return nil
}
