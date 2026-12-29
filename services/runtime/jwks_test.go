package runtime

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestVerifyJWTSignatureAcceptsJWTFormatES256(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	header, err := json.Marshal(map[string]any{"alg": "ES256", "kid": "k1"})
	if err != nil {
		t.Fatalf("header: %v", err)
	}
	claims, err := json.Marshal(map[string]any{"sub": "agent"})
	if err != nil {
		t.Fatalf("claims: %v", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	token := signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)

	got, err := VerifyJWTSignature(token, &key.PublicKey)
	if err != nil {
		t.Fatalf("VerifyJWTSignature: %v", err)
	}
	if got["sub"] != "agent" {
		t.Fatalf("claims = %v, want sub agent", got)
	}
}

func TestParseJWKRejectsInvalidRSAExponent(t *testing.T) {
	n := base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1})
	for name, e := range map[string]string{
		"too long":     base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
		"leading zero": base64.RawURLEncoding.EncodeToString([]byte{0, 1, 0, 1}),
		"exponent one": base64.RawURLEncoding.EncodeToString([]byte{1}),
		"empty":        "",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseJWK(map[string]any{"kty": "RSA", "n": n, "e": e}); err == nil {
				t.Fatalf("parseJWK accepted invalid exponent %q", e)
			}
		})
	}
	if key, err := parseJWK(map[string]any{
		"kty": "RSA", "n": n, "e": base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1}),
	}); err != nil || key.(*rsa.PublicKey).E != 65537 {
		t.Fatalf("parseJWK = %v, %v, want exponent 65537", key, err)
	}
}
