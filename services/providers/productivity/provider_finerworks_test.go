package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const finerworksTestCredentials = `{"apiKey":"web-key","appKey":"app-key"}`

func finerworksTestExecutor(t *testing.T, handler http.HandlerFunc) *finerworksExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFinerworksExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func finerworksExecute(executor *finerworksExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFinerworksExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"finerworks.list_product_types", nil, "/v3/list_product_types"},
		{"finerworks.list_media_types", nil, "/v3/list_media_types"},
		{"finerworks.list_style_types", nil, "/v3/list_style_types"},
		{"finerworks.get_prices", map[string]any{"productId": float64(12)}, "/v3/get_prices"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, webKey, appKey string
			var body map[string]any
			executor := finerworksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, webKey, appKey = r.Method, r.URL.Path, r.Header.Get("web_api_key"), r.Header.Get("app_key")
				if r.Body != nil && r.ContentLength != 0 {
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})

			out, err := finerworksExecute(executor, tc.action, tc.input, finerworksTestCredentials)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != http.MethodPost || path != tc.path || webKey != "web-key" || appKey != "app-key" {
				t.Fatalf("request = %s %s web=%q app=%q", method, path, webKey, appKey)
			}
			for key, want := range tc.input {
				if got, ok := body[key]; !ok || got != want {
					t.Fatalf("body %s = %#v, want %#v", key, got, want)
				}
			}
			record, ok := out.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFinerworksExecutorCredentialValidation(t *testing.T) {
	t.Parallel()

	executor := finerworksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":"web-key"}`, `{"apiKey":"web-key","appKey":"  "}`} {
		_, err := finerworksExecute(executor, "finerworks.list_product_types", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := finerworksExecute(executor, "finerworks.unknown", nil, finerworksTestCredentials)
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}

func TestFinerworksExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := finerworksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad web-key app-key"}`))
	})
	_, err := finerworksExecute(executor, "finerworks.list_product_types", nil, finerworksTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "web-key") || strings.Contains(err.Error(), "app-key") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := finerworksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = finerworksExecute(rateLimited, "finerworks.get_prices", map[string]any{"productId": 12}, finerworksTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
