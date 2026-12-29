package runtime

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestBotFrameworkKeysRefreshesUnknownKidWithoutDoubleUnlock(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA", "kid": "k1",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}},
		})
	}))
	t.Cleanup(server.Close)

	keys := NewBotFrameworkKeys("https://api.botframework.com", server.URL)
	ctx := context.Background()
	if _, err := keys.key(ctx, "k1"); err != nil {
		t.Fatalf("known kid: %v", err)
	}
	for range 2 {
		if _, err := keys.key(ctx, "missing"); err == nil {
			t.Fatal("unknown kid must fail verification")
		}
	}
}

func TestVerifySlackEventValidatesFormEnvelope(t *testing.T) {
	const secret = "signing-secret"
	now := time.Now()
	timestamp := strconv.FormatInt(now.Unix(), 10)
	sign := func(body string) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte("v0:" + timestamp + ":"))
		mac.Write([]byte(body))
		return "v0=" + hex.EncodeToString(mac.Sum(nil))
	}
	call := func(values url.Values) (map[string]any, error) {
		body := values.Encode()
		return VerifySlackEvent(timestamp, sign(body), []byte(body), "A123", secret, "application/x-www-form-urlencoded", now)
	}

	valid, err := call(url.Values{"type": {"url_verification"}, "api_app_id": {"A123"}, "challenge": {"c1"}})
	if err != nil || valid["challenge"] != "c1" {
		t.Fatalf("valid form = %v, %v; want challenge c1", valid, err)
	}
	_, err = call(url.Values{"type": {"url_verification"}, "api_app_id": {"A999"}, "challenge": {"c1"}})
	var failure *EventVerificationError
	if !errors.As(err, &failure) || failure.Code != "webhook_app_mismatch" {
		t.Fatalf("mismatched app = %v, want webhook_app_mismatch", err)
	}
	_, err = call(url.Values{"api_app_id": {"A123"}})
	if !errors.As(err, &failure) || failure.Code != "invalid_event_payload" {
		t.Fatalf("missing type = %v, want invalid_event_payload", err)
	}
}

func TestValidTeamsServiceURL(t *testing.T) {
	for _, raw := range []string{
		"https://smba.trafficmanager.net/amer/",
		"https://teams.microsoft.com/api",
		"https://teams.microsoft.us/api",
	} {
		if !validTeamsServiceURL(raw) {
			t.Fatalf("validTeamsServiceURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{
		"", "http://smba.trafficmanager.net/amer/", "https://evil.test/",
		"https://smba.trafficmanager.net.evil.test/", "https://user@smba.trafficmanager.net/",
	} {
		if validTeamsServiceURL(raw) {
			t.Fatalf("validTeamsServiceURL(%q) = true, want false", raw)
		}
	}
}
