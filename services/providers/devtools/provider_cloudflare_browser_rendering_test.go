package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cloudflare_browser_renderingTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer","values":{"accountId":"test-account"}}`

func newCloudflareBrowserRenderingTestExecutor(t *testing.T, handler http.HandlerFunc) *CloudflareBrowserRenderingExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCloudflareBrowserRenderingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestCloudflareBrowserRenderingActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "cloudflare_browser_rendering.list_accounts", input: map[string]any{}},
		{action: "cloudflare_browser_rendering.get_html_content", input: map[string]any{"accountId": "test-account"}},
		{action: "cloudflare_browser_rendering.get_json", input: map[string]any{"accountId": "test-account"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newCloudflareBrowserRenderingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: cloudflare_browser_renderingTestCredentials, Input: tc.input,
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

func TestCloudflareBrowserRenderingValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newCloudflareBrowserRenderingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_browser_rendering.list_accounts", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_browser_rendering.scrape_elements", Credentials: cloudflare_browser_renderingTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_browser_rendering" + ".unknown", Credentials: cloudflare_browser_renderingTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newCloudflareBrowserRenderingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_browser_rendering.list_accounts", Credentials: cloudflare_browser_renderingTestCredentials, Input: map[string]any{}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newCloudflareBrowserRenderingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_browser_rendering.list_accounts", Credentials: cloudflare_browser_renderingTestCredentials, Input: map[string]any{}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
