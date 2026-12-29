package finance

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func waffoTestCredential(t *testing.T) string {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	raw, err := json.Marshal(map[string]string{"merchantId": "m-1", "privateKey": string(block)})
	if err != nil {
		t.Fatalf("marshal credential: %v", err)
	}

	return string(raw)
}

func newWaffoTestExecutor(t *testing.T, handler http.HandlerFunc) *waffoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &waffoExecutor{client: server.Client(), baseURL: server.URL}
}

func TestWaffoActions(t *testing.T) {
	t.Parallel()

	credential := waffoTestCredential(t)
	var parsed map[string]string
	_ = json.Unmarshal([]byte(credential), &parsed)
	key, err := waffoParsePrivateKey(parsed["privateKey"])
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	executor := newWaffoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-merchant-id") != "m-1" || r.Header.Get("x-timestamp") == "" || r.Header.Get("x-signature") == "" {
			t.Errorf("headers = %v", r.Header)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		encoded, _ := json.Marshal(body)
		sum := sha256.Sum256(encoded)
		canonical := strings.Join([]string{"POST", r.URL.Path, r.Header.Get("x-timestamp"), base64.StdEncoding.EncodeToString(sum[:])}, "\n")
		digest := sha256.Sum256([]byte(canonical))
		signature, _ := base64.StdEncoding.DecodeString(r.Header.Get("x-signature"))
		if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
			t.Errorf("signature invalid: %v", err)
		}
		switch r.URL.Path {
		case "/v1/actions/store/create-store":
			_, _ = w.Write([]byte(`{"data":{"store":{"id":"s-1"}}}`))
		case "/v1/graphql":
			_, _ = w.Write([]byte(`{"data":{"stores":[{"id":"s-1"}]}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "waffo.create_store", Credentials: credential,
		Input: map[string]any{"name": "Shop"},
	})
	if err != nil || out.(map[string]any)["store"].(map[string]any)["id"] != "s-1" {
		t.Fatalf("create_store = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "waffo.list_stores", Credentials: credential,
	})
	if err != nil || len(out.(map[string]any)["stores"].([]any)) != 1 {
		t.Fatalf("list_stores = %#v, %v", out, err)
	}
}

func TestWaffoErrors(t *testing.T) {
	t.Parallel()

	credential := waffoTestCredential(t)
	executor := newWaffoTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad signature"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "waffo.list_stores", Credentials: credential,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	for _, bad := range []string{``, `not-json`, `{"merchantId":"m-1","privateKey":"not-pem"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "waffo.list_stores", Credentials: bad,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "waffo.list_products", Credentials: credential,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waffo.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
