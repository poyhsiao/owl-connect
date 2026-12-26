package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pdflessTestCredentials = `{"apiKey":"pdflesssecret"}`

func newPdflessTestExecutor(t *testing.T, handler http.HandlerFunc) *pdflessExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPdflessExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPdflessActions(t *testing.T) {
	t.Parallel()

	executor := newPdflessTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "pdflesssecret" {
			t.Errorf("apikey = %q", r.Header.Get("apikey"))
		}
		switch r.URL.Path {
		case "/v1/workspaces":
			_, _ = w.Write([]byte(`{"data":{"name":"Acme","active":true,"created":"2026-01-01","quota":100,"remainingQuota":80}}`))
		case "/v1/document-templates":
			if r.URL.Query().Get("Page") != "2" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"t1","name":"Invoice","created":"2026-01-02"}],"pagination":{"page":2,"pageSize":10,"totalItems":1,"totalPages":1}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	workspace, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfless.get_workspace", Credentials: pdflessTestCredentials})
	if err != nil {
		t.Fatalf("get_workspace: %v", err)
	}
	if workspace.(map[string]any)["workspace"].(map[string]any)["name"] != "Acme" {
		t.Fatalf("workspace = %v", workspace)
	}

	templates, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pdfless.list_document_templates", Credentials: pdflessTestCredentials,
		Input: map[string]any{"page": 2, "pageSize": 10},
	})
	if err != nil {
		t.Fatalf("list_document_templates: %v", err)
	}
	result := templates.(map[string]any)
	if len(result["templates"].([]any)) != 1 || result["pagination"].(map[string]any)["page"] != 2 {
		t.Fatalf("templates = %v", result)
	}
}

func TestPdflessValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPdflessTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad pdflesssecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfless.get_workspace", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfless.list_document_templates", Credentials: pdflessTestCredentials, Input: map[string]any{"page": "x"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfless.unknown", Credentials: pdflessTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfless.get_workspace", Credentials: pdflessTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pdflesssecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPdflessTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfless.get_workspace", Credentials: pdflessTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
