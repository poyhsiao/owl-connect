package providers

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"time"

	"app/services/contract"
)

// AppleES256JWT signs a JOSE ES256 JWT with an Apple .p8 EC P-256 private key.
// It accepts PKCS#8 ("PRIVATE KEY") and SEC1 ("EC PRIVATE KEY") PEM, with
// escaped literal "\n" line breaks restored. Key parsing failures never echo
// the PEM contents.
func AppleES256JWT(keyPEM, keyID string, claims map[string]any, lifetimeSeconds int64, now time.Time) (string, error) {
	if strings.TrimSpace(keyID) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Apple credential needs keyId.")
	}
	text := strings.ReplaceAll(strings.TrimSpace(keyPEM), `\n`, "\n")
	block, _ := pem.Decode([]byte(text))
	if block == nil || (block.Type != "PRIVATE KEY" && block.Type != "EC PRIVATE KEY") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Apple privateKey must be an EC P-256 PEM private key.")
	}
	var parsed any
	var err error
	if block.Type == "PRIVATE KEY" {
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	} else {
		parsed, err = x509.ParseECPrivateKey(block.Bytes)
	}
	if err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Apple privateKey must be an EC P-256 PEM private key.")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Apple privateKey must be an EC P-256 PEM private key.")
	}

	issuedAt := now.Unix()
	payload := make(map[string]any, len(claims)+2)
	for k, v := range claims {
		payload[k] = v
	}
	payload["iat"] = issuedAt
	payload["exp"] = issuedAt + lifetimeSeconds

	encode := func(value any) (string, error) {
		raw, err := json.Marshal(value)
		if err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Apple JWT claims are invalid.")
		}
		return base64.RawURLEncoding.EncodeToString(raw), nil
	}
	header, err := encode(map[string]string{"alg": "ES256", "kid": keyID, "typ": "JWT"})
	if err != nil {
		return "", err
	}
	body, err := encode(payload)
	if err != nil {
		return "", err
	}
	signingInput := header + "." + body
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Apple privateKey could not sign the JWT.")
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}
