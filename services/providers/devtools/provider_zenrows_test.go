package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zenrowsTestCredentials = `{"apiKey":"test-secret"}`

func newZenrowsTestExecutor(t *testing.T, handler http.HandlerFunc) *ZenrowsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZenRowsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZenrowsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "zenrows.extract_css", input: map[string]any{"url": "sample", "css_selectors": map[string]any{"x": "y"}}},
		{action: "zenrows.fetch_html", input: map[string]any{"url": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newZenrowsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("apikey") != "test-secret" {
					t.Errorf("missing auth query")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: zenrowsTestCredentials, Input: tc.input,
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

func TestZenrowsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZenrowsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zenrows.extract_css", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zenrows.extract_css", Credentials: zenrowsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zenrows" + ".unknown", Credentials: zenrowsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newZenrowsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zenrows.extract_css", Credentials: zenrowsTestCredentials, Input: map[string]any{"url": "sample", "css_selectors": map[string]any{"x": "y"}}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newZenrowsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zenrows.extract_css", Credentials: zenrowsTestCredentials, Input: map[string]any{"url": "sample", "css_selectors": map[string]any{"x": "y"}}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
