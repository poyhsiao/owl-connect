package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const uploadcareTestCredentials = `{"apiKey":"test-secret","publicKey":"test-public"}`

func newUploadcareTestExecutor(t *testing.T, handler http.HandlerFunc) *UploadcareExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUploadcareExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUploadcareActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "uploadcare.get_file_info", input: map[string]any{"uuid": "file-1"}},
		{action: "uploadcare.get_group_info", input: map[string]any{"uuid": "file-1"}},
		{action: "uploadcare.delete_file", input: map[string]any{"uuid": "file-1"}},
		{action: "uploadcare.store_file", input: map[string]any{"uuid": "file-1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newUploadcareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.Header.Get("authorization"), "Uploadcare test-public:") || r.Header.Get("date") == "" {
					t.Errorf("missing signed auth header")
				}
				if r.Header.Get("accept") != "application/vnd.uploadcare-v0.7+json" {
					t.Errorf("missing accept header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: uploadcareTestCredentials, Input: tc.input,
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

func TestUploadcareValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newUploadcareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uploadcare.get_file_info", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uploadcare.delete_file", Credentials: uploadcareTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uploadcare" + ".unknown", Credentials: uploadcareTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newUploadcareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uploadcare.get_file_info", Credentials: uploadcareTestCredentials, Input: map[string]any{"uuid": "file-1"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newUploadcareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uploadcare.get_file_info", Credentials: uploadcareTestCredentials, Input: map[string]any{"uuid": "file-1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
