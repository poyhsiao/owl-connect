package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const wappalyzerTestCredentials = `{"apiKey":"test-secret"}`

func newWappalyzerTestExecutor(t *testing.T, handler http.HandlerFunc) *WappalyzerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWappalyzerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWappalyzerActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "wappalyzer.find_subdomains", input: map[string]any{"domains": []any{"example.com"}, "urls": []any{"https://example.com"}}},
		{action: "wappalyzer.get_credits_balance", input: map[string]any{"domains": []any{"example.com"}, "urls": []any{"https://example.com"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newWappalyzerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: wappalyzerTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestWappalyzerValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWappalyzerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wappalyzer.find_subdomains", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wappalyzer.find_subdomains", Credentials: wappalyzerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wappalyzer" + ".unknown", Credentials: wappalyzerTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newWappalyzerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wappalyzer.find_subdomains", Credentials: wappalyzerTestCredentials, Input: map[string]any{"domains": []any{"example.com"}, "urls": []any{"https://example.com"}}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newWappalyzerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "wappalyzer.find_subdomains", Credentials: wappalyzerTestCredentials, Input: map[string]any{"domains": []any{"example.com"}, "urls": []any{"https://example.com"}}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
