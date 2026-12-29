package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cloudflare_r2TestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer","values":{"accountId":"test-account"}}`

func newCloudflareR2TestExecutor(t *testing.T, handler http.HandlerFunc) *CloudflareR2Executor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCloudflareR2Executor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestCloudflareR2Actions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "cloudflare_r2.download_object", input: map[string]any{"bucketName": "sample", "objectKey": "sample"}},
		{action: "cloudflare_r2.get_account_metrics", input: map[string]any{}},
		{action: "cloudflare_r2.add_custom_domain", input: map[string]any{"bucketName": "sample", "domain": "sample", "zoneId": "sample"}},
		{action: "cloudflare_r2.create_bucket", input: map[string]any{"name": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newCloudflareR2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: cloudflare_r2TestCredentials, Input: tc.input,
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

func TestCloudflareR2ValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newCloudflareR2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_r2.download_object", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_r2.add_custom_domain", Credentials: cloudflare_r2TestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_r2" + ".unknown", Credentials: cloudflare_r2TestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newCloudflareR2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_r2.download_object", Credentials: cloudflare_r2TestCredentials, Input: map[string]any{"bucketName": "sample", "objectKey": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newCloudflareR2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloudflare_r2.download_object", Credentials: cloudflare_r2TestCredentials, Input: map[string]any{"bucketName": "sample", "objectKey": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
