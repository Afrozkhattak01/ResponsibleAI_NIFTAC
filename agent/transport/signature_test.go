package transport

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
)

func generateTestKeypair(t *testing.T) (publicKeyB64 string, sign func(body []byte) string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("generating test keypair: %v", err)
	}
	return base64.StdEncoding.EncodeToString(pub), func(body []byte) string {
		return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body))
	}
}

func TestVerifySignatureAcceptsAValidSignature(t *testing.T) {
	publicKeyB64, sign := generateTestKeypair(t)
	body := []byte(`{"personnel":[]}`)

	if err := verifySignature(body, sign(body), publicKeyB64); err != nil {
		t.Fatalf("expected a valid signature to verify, got: %v", err)
	}
}

func TestVerifySignatureRejectsATamperedBody(t *testing.T) {
	publicKeyB64, sign := generateTestKeypair(t)
	body := []byte(`{"personnel":[]}`)
	signature := sign(body)

	if err := verifySignature(append(body, ' '), signature, publicKeyB64); err == nil {
		t.Fatal("expected a tampered body to fail verification")
	}
}

func TestVerifySignatureRejectsASignatureFromADifferentKey(t *testing.T) {
	_, signWithWrongKey := generateTestKeypair(t)
	publicKeyB64, _ := generateTestKeypair(t) // a different keypair's public key
	body := []byte(`{"personnel":[]}`)

	if err := verifySignature(body, signWithWrongKey(body), publicKeyB64); err == nil {
		t.Fatal("expected a signature from a different key to fail verification")
	}
}

func TestVerifySignatureFailsClosedWhenNoPublicKeyConfigured(t *testing.T) {
	_, sign := generateTestKeypair(t)
	body := []byte(`{"personnel":[]}`)

	if err := verifySignature(body, sign(body), ""); err == nil {
		t.Fatal("expected verification to fail closed when no public key is configured")
	}
}

func TestVerifySignatureFailsClosedWhenNoSignatureHeaderPresent(t *testing.T) {
	publicKeyB64, _ := generateTestKeypair(t)
	body := []byte(`{"personnel":[]}`)

	if err := verifySignature(body, "", publicKeyB64); err == nil {
		t.Fatal("expected verification to fail closed when the response carries no signature")
	}
}

func TestVerifySignatureRejectsMalformedBase64(t *testing.T) {
	publicKeyB64, _ := generateTestKeypair(t)
	body := []byte(`{"personnel":[]}`)

	if err := verifySignature(body, "not-valid-base64!!!", publicKeyB64); err == nil {
		t.Fatal("expected malformed signature base64 to fail verification")
	}
}
