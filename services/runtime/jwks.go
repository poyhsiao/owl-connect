package runtime

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/auth"

	"app/models"
)

// JWT/JWKS deployment configuration. All three values must be set together;
// a partial configuration is a deployment error and never falls back to
// accepting unverified tokens.
const (
	EnvRuntimeJWKSURI     = "OWL_RUNTIME_JWKS_URI"
	EnvRuntimeJWTIssuer   = "OWL_RUNTIME_JWT_ISSUER"
	EnvRuntimeJWTAudience = "OWL_RUNTIME_JWT_AUDIENCE"
)

// Bot Framework SDKs allow clock skew; runtime JWTs use zero tolerance.
const jwtClockTolerance = 5 * time.Minute

// AuthenticateBearer accepts either a stored workspace Runtime Token or a
// verified JWT carrying a positive workspace_id claim. JWT principals have
// ID=0 and no grants, so deployment/workspace policy must explicitly allow
// their actions and connections.
func AuthenticateBearer(ctx context.Context, plaintext string, verifier *JWTVerifier) (*models.RuntimeToken, error) {
	token, err := AuthenticateRuntimeToken(ctx, plaintext)
	if err == nil && token != nil {
		return token, nil
	}
	if verifier != nil {
		if claims, verifyErr := verifier.Verify(ctx, plaintext); verifyErr == nil {
			if wsID, ok := jwtWorkspaceID(claims["workspace_id"]); ok {
				token := &models.RuntimeToken{WorkspaceID: wsID}
				if exp, ok := numericClaim(claims["exp"]); ok {
					expires := time.Unix(int64(exp), 0)
					token.ExpiresAt = &expires
				}
				return token, nil
			}
			return nil, auth.ErrUnauthenticated
		}
	}

	return token, err
}

func jwtWorkspaceID(raw any) (int64, bool) {
	switch v := raw.(type) {
	case float64:
		return int64(v), v > 0 && v == float64(int64(v))
	case json.Number:
		n, err := v.Int64()
		return n, err == nil && n > 0
	case int64:
		return v, v > 0
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil && n > 0
	default:
		return 0, false
	}
}

// JWTVerifier verifies RS256/ES256 JWTs against a remote JWKS document.
type JWTVerifier struct {
	jwksURI  string
	issuer   string
	audience string
	client   *http.Client

	mu    sync.Mutex
	keys  map[string]any
	until time.Time
}

// NewJWTVerifier validates the deployment's JWKS configuration. All three
// parameters are empty when JWT auth is disabled; a partial set is rejected.
func NewJWTVerifier(jwksURI, issuer, audience string) (*JWTVerifier, error) {
	values := []string{strings.TrimSpace(jwksURI), strings.TrimSpace(issuer), strings.TrimSpace(audience)}
	empty := 0
	for _, v := range values {
		if v == "" {
			empty++
		}
	}
	if empty == 3 {
		return nil, nil
	}
	if empty > 0 {
		return nil, fmt.Errorf("%s, %s and %s must all be set", EnvRuntimeJWKSURI, EnvRuntimeJWTIssuer, EnvRuntimeJWTAudience)
	}
	parsed, err := url.Parse(values[0])
	if err != nil {
		return nil, fmt.Errorf("invalid JWKS URI: %w", err)
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return nil, errors.New("JWKS URI must be HTTPS or HTTP on a loopback host")
	}

	return &JWTVerifier{
		jwksURI:  values[0],
		issuer:   values[1],
		audience: values[2],
		client:   &http.Client{Timeout: 5 * time.Second},
	}, nil
}

// RuntimeJWTVerifier builds the verifier from deployment configuration.
func RuntimeJWTVerifier() (*JWTVerifier, error) {
	return NewJWTVerifier(
		os.Getenv(EnvRuntimeJWKSURI),
		os.Getenv(EnvRuntimeJWTIssuer),
		os.Getenv(EnvRuntimeJWTAudience),
	)
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "::1" || strings.HasPrefix(host, "127.")
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type jwtParts struct {
	header    jwtHeader
	claims    map[string]any
	digest    [32]byte
	signature []byte
}

func decodeJWTParts(token string) (jwtParts, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return jwtParts{}, errors.New("malformed JWT")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return jwtParts{}, errors.New("malformed JWT header")
	}
	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return jwtParts{}, errors.New("malformed JWT header")
	}
	if header.Alg != "RS256" && header.Alg != "ES256" {
		return jwtParts{}, errors.New("unsupported JWT algorithm")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return jwtParts{}, errors.New("malformed JWT payload")
	}
	var claims map[string]any
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return jwtParts{}, errors.New("malformed JWT payload")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return jwtParts{}, errors.New("malformed JWT signature")
	}

	return jwtParts{
		header:    header,
		claims:    claims,
		digest:    sha256.Sum256([]byte(parts[0] + "." + parts[1])),
		signature: sig,
	}, nil
}

// Verify checks the signature, issuer, audience, algorithm and time claims of
// one JWT, returning its verified claims.
func (v *JWTVerifier) Verify(ctx context.Context, token string) (map[string]any, error) {
	if v == nil {
		return nil, errors.New("JWT verification is not configured")
	}
	parsed, err := decodeJWTParts(token)
	if err != nil {
		return nil, err
	}
	if parsed.header.Kid == "" {
		return nil, errors.New("missing JWT key id")
	}
	if err := v.validateClaims(parsed.claims, time.Now()); err != nil {
		return nil, err
	}
	key, err := v.key(ctx, parsed.header.Kid)
	if err != nil {
		return nil, err
	}
	if !verifySignature(key, parsed.header.Alg, parsed.digest[:], parsed.signature) {
		return nil, errors.New("invalid JWT signature")
	}

	return parsed.claims, nil
}

func (v *JWTVerifier) validateClaims(claims map[string]any, now time.Time) error {
	if claims["iss"] != v.issuer {
		return errors.New("invalid JWT issuer")
	}
	if !audienceMatches(claims["aud"], v.audience) {
		return errors.New("invalid JWT audience")
	}
	exp, ok := numericClaim(claims["exp"])
	if !ok {
		return errors.New("JWT is missing exp")
	}
	if !now.Before(time.Unix(int64(exp), 0)) {
		return errors.New("JWT expired")
	}
	if raw, exists := claims["nbf"]; exists {
		nbf, ok := numericClaim(raw)
		if !ok || now.Before(time.Unix(int64(nbf), 0)) {
			return errors.New("JWT not yet valid")
		}
	}

	return nil
}

func numericClaim(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case int64:
		return float64(v), true
	case string:
		f, err := strconv.ParseFloat(v, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func audienceMatches(raw any, expected string) bool {
	switch aud := raw.(type) {
	case string:
		return aud == expected
	case []any:
		for _, item := range aud {
			if s, ok := item.(string); ok && s == expected {
				return true
			}
		}
	}

	return false
}

func (v *JWTVerifier) key(ctx context.Context, kid string) (any, error) {
	v.mu.Lock()
	if v.keys != nil && time.Now().Before(v.until) {
		key, ok := v.keys[kid]
		v.mu.Unlock()
		if ok {
			return key, nil
		}
		// Unknown kid: refresh once in case the issuer rotated keys.
	} else {
		v.mu.Unlock()
	}
	return v.refresh(ctx, kid)
}

func (v *JWTVerifier) refresh(ctx context.Context, kid string) (any, error) {
	keys, err := fetchJWKS(ctx, v.client, v.jwksURI)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	v.keys, v.until = keys, time.Now().Add(time.Hour)
	v.mu.Unlock()
	key, ok := keys[kid]
	if !ok {
		return nil, errors.New("unknown JWT key id")
	}

	return key, nil
}

// fetchJWKSEntries reads the raw key entries of a JWKS document.
func fetchJWKSEntries(ctx context.Context, client *http.Client, uri string) ([]map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch JWKS: status %d", resp.StatusCode)
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return nil, fmt.Errorf("decode JWKS: body exceeds 1 MiB")
	}
	var doc struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode JWKS: %w", err)
	}

	return doc.Keys, nil
}

// fetchJWKS reads a JWKS document and returns parsed public keys by kid.
func fetchJWKS(ctx context.Context, client *http.Client, uri string) (map[string]any, error) {
	entries, err := fetchJWKSEntries(ctx, client, uri)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]any, len(entries))
	for _, raw := range entries {
		id, _ := raw["kid"].(string)
		if id == "" {
			continue
		}
		key, err := parseJWK(raw)
		if err != nil {
			continue
		}
		keys[id] = key
	}

	return keys, nil
}

func parseJWK(raw map[string]any) (any, error) {
	decode := func(field string) ([]byte, error) {
		s, _ := raw[field].(string)
		if s == "" {
			return nil, fmt.Errorf("missing %s", field)
		}
		return base64.RawURLEncoding.DecodeString(s)
	}
	switch raw["kty"] {
	case "RSA":
		n, err := decode("n")
		if err != nil {
			return nil, err
		}
		e, err := decode("e")
		if err != nil {
			return nil, err
		}
		if len(e) == 0 || len(e) > 4 || e[0] == 0 {
			return nil, errors.New("invalid RSA exponent")
		}
		var exponent uint32
		for _, b := range e {
			exponent = exponent<<8 | uint32(b)
		}
		if exponent < 2 {
			return nil, errors.New("invalid RSA exponent")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(exponent)}, nil
	case "EC":
		if raw["crv"] != "P-256" {
			return nil, errors.New("unsupported EC curve")
		}
		x, err := decode("x")
		if err != nil {
			return nil, err
		}
		y, err := decode("y")
		if err != nil {
			return nil, err
		}
		return &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}, nil
	default:
		return nil, errors.New("unsupported JWK key type")
	}
}

func verifySignature(key any, alg string, digest, sig []byte) bool {
	switch alg {
	case "RS256":
		pub, ok := key.(*rsa.PublicKey)
		return ok && rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest, sig) == nil
	case "ES256":
		pub, ok := key.(*ecdsa.PublicKey)
		if !ok || len(sig) != 64 {
			return false
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		return ecdsa.Verify(pub, digest, r, s)
	default:
		return false
	}
}

// VerifyJWTSignature verifies a JWT with a caller-supplied public key, without
// rechecking issuer or audience.
func VerifyJWTSignature(token string, key any) (map[string]any, error) {
	parsed, err := decodeJWTParts(token)
	if err != nil {
		return nil, err
	}
	if !verifySignature(key, parsed.header.Alg, parsed.digest[:], parsed.signature) {
		return nil, errors.New("invalid JWT signature")
	}

	return parsed.claims, nil
}
