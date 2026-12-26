package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sellerspriteTestCredentials = `{"apiKey":"sellersprite-secret"}`

func newSellerspriteTestExecutor(t *testing.T, handler http.HandlerFunc) *sellerspriteExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSellerspriteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSellerspriteActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sellersprite.get_api_usage", http.MethodGet, "/v1/visits", nil, `{"code":"OK","data":{"visits":3}}`},
		{"sellersprite.get_asin_detail", http.MethodGet, "/v1/asin/US/B000000001", map[string]any{"marketplace": "US", "asin": "b000000001"}, `{"code":"OK","data":{"asin":"B000000001"}}`},
		{"sellersprite.lookup_competitors", http.MethodPost, "/v1/product/competitor-lookup", map[string]any{"marketplace": "US", "month": "202601"}, `{"code":"OK","data":{"pages":1,"page":1,"size":10,"total":1,"items":[{"asin":"B000000001"}]}}`},
		{"sellersprite.research_products", http.MethodPost, "/v1/product/research", map[string]any{"marketplace": "US", "keyword": "shoes"}, `{"code":"OK","data":{"pages":1,"page":1,"size":10,"total":1,"items":[{"asin":"B000000002"}]}}`},
		{"sellersprite.reverse_asin_keywords", http.MethodPost, "/v1/traffic/keyword", map[string]any{"marketplace": "US", "asin": "B000000001"}, `{"code":"OK","data":{"marketplace":"US","asin":"B000000001","total":1,"items":[{"keyword":"shoe"}],"stats":[]}}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSellerspriteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.Header.Get("secret-key"); got != "sellersprite-secret" {
					t.Errorf("secret-key = %q", got)
				}
				if r.Header.Get("x-request-id") == "" {
					t.Error("x-request-id missing")
				}
				if tc.method == http.MethodPost {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if body["marketplace"] != "US" {
						t.Errorf("body = %#v", body)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sellerspriteTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSellerspriteValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSellerspriteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":"ERROR_SECRET_KEY_INVALID","message":"sellersprite-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite.get_api_usage", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite.get_asin_detail", Credentials: sellerspriteTestCredentials, Input: map[string]any{"marketplace": "ZZ", "asin": "B000000001"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite.get_asin_detail", Credentials: sellerspriteTestCredentials, Input: map[string]any{"marketplace": "US", "asin": "short"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite.get_api_usage", Credentials: sellerspriteTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sellersprite-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite.unknown", Credentials: sellerspriteTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSellerspriteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":"ERROR_VISIT_MAX","message":"quota exhausted"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sellersprite.get_api_usage", Credentials: sellerspriteTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
