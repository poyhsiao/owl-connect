package runtime

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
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
