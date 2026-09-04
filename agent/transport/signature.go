package transport

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
)

// verifySignature checks an Ed25519 signature (base64) over body against a
// base64-encoded raw public key. Both being non-empty is required — an
// unconfigured public key must fail closed, not be treated as "nothing to
// verify."
func verifySignature(body []byte, signatureB64, publicKeyB64 string) error {
	if publicKeyB64 == "" {
		return fmt.Errorf("no signing public key configured for this endpoint")
	}
	if signatureB64 == "" {
		return fmt.Errorf("response carried no X-Signature header")
	}

	publicKey, err := base64.StdEncoding.DecodeString(publicKeyB64)
	if err != nil {
		return fmt.Errorf("decoding configured public key: %w", err)
	}
	if len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("configured public key is %d bytes, want %d", len(publicKey), ed25519.PublicKeySize)
	}

	signature, err := base64.StdEncoding.DecodeString(signatureB64)
	if err != nil {
		return fmt.Errorf("decoding response signature: %w", err)
	}

	if !ed25519.Verify(ed25519.PublicKey(publicKey), body, signature) {
		return fmt.Errorf("signature does not match response body")
	}
	return nil
}
