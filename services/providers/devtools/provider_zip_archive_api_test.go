package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const zip_archive_apiTestCredentials = `{"apiKey":"test-secret"}`

func newZipArchiveApiTestExecutor(t *testing.T, handler http.HandlerFunc) *ZipArchiveApiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewZipArchiveAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestZipArchiveApiActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "zip_archive_api.compress_files", input: map[string]any{"fileUrls": []any{"x"}}},
		{action: "zip_archive_api.extract_archive", input: map[string]any{"fileUrl": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newZipArchiveApiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("secret") != "test-secret" {
					t.Errorf("missing auth query")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: zip_archive_apiTestCredentials, Input: tc.input,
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

func TestZipArchiveApiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newZipArchiveApiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zip_archive_api.compress_files", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zip_archive_api.compress_files", Credentials: zip_archive_apiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zip_archive_api" + ".unknown", Credentials: zip_archive_apiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newZipArchiveApiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zip_archive_api.compress_files", Credentials: zip_archive_apiTestCredentials, Input: map[string]any{"fileUrls": []any{"x"}}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newZipArchiveApiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "zip_archive_api.compress_files", Credentials: zip_archive_apiTestCredentials, Input: map[string]any{"fileUrls": []any{"x"}}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
