package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const urlscanTestCredentials = `{"apiKey":"urlscan-secret"}`

func newUrlscanTestExecutor(t *testing.T, handler http.HandlerFunc) *urlscanExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUrlscanExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUrlscanActions(t *testing.T) {
	t.Parallel()

	executor := newUrlscanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("API-Key"); got != "urlscan-secret" {
			t.Errorf("API-Key = %q", got)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/scan/":
			_, _ = w.Write([]byte(`{"message":"Submission successful","uuid":"u1","result":"https://urlscan.io/result/u1","api":"https://urlscan.io/api/v1/result/u1","visibility":"public","url":"https://example.com"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/result/u1/":
			_, _ = w.Write([]byte(`{"uuid":"u1","page":{"url":"https://example.com"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/search/":
			if r.URL.Query().Get("q") != "example.com" {
				t.Errorf("q = %q", r.URL.Query().Get("q"))
			}
			_, _ = w.Write([]byte(`{"total":1,"has_more":false,"results":[{"task":{"uuid":"u1"},"sort":["2026-01-01",1]}]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	submitted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "urlscan.submit_scan", Credentials: urlscanTestCredentials,
		Input: map[string]any{"url": "https://example.com", "tags": []any{"test"}},
	})
	if err != nil {
		t.Fatalf("submit_scan: %v", err)
	}
	result, ok := submitted.(map[string]any)
	if !ok || result["uuid"] != "u1" || result["resultUrl"] != "https://urlscan.io/result/u1" {
		t.Fatalf("submit_scan output = %#v", submitted)
	}

	got, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "urlscan.get_result", Credentials: urlscanTestCredentials,
		Input: map[string]any{"uuid": "u1"},
	})
	if err != nil {
		t.Fatalf("get_result: %v", err)
	}
	result, ok = got.(map[string]any)
	if !ok || result["uuid"] != "u1" {
		t.Fatalf("get_result output = %#v", got)
	}

	searched, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "urlscan.search_scans", Credentials: urlscanTestCredentials,
		Input: map[string]any{"query": "example.com", "searchAfter": []any{"2026-01-01", 1}},
	})
	if err != nil {
		t.Fatalf("search_scans: %v", err)
	}
	result, ok = searched.(map[string]any)
	if !ok || result["hasMore"] != false || result["nextSearchAfter"] == nil {
		t.Fatalf("search_scans output = %#v", searched)
	}
}

func TestUrlscanValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newUrlscanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid urlscan-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "urlscan.get_result", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "urlscan.submit_scan", Credentials: urlscanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "urlscan.unknown", Credentials: urlscanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "urlscan.get_result", Credentials: urlscanTestCredentials,
		Input: map[string]any{"uuid": "u1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "urlscan-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newUrlscanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "urlscan.get_result", Credentials: urlscanTestCredentials,
		Input: map[string]any{"uuid": "u1"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
