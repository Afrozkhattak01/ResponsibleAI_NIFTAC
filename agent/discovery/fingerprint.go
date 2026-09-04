package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// Fingerprint returns a stable SHA-256 identity for the executable at path,
// matching the backend's binary_hash fingerprint_type (backend/models.py's
// FingerprintType). Apps whose install path can't be resolved from the
// registry have no Path and are never fingerprinted — inventing a
// name-based substitute would mislabel it as a binary_hash to the backend,
// so those apps are simply skipped rather than reported with a fabricated
// identity.
func Fingerprint(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("opening %s for fingerprinting: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hashing %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
