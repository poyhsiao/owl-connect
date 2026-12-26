package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pdfmonkeyTestCredentials = `{"apiKey":"pdfmonkeysecret"}`

func newPdfmonkeyTestExecutor(t *testing.T, handler http.HandlerFunc) *pdfmonkeyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPdfmonkeyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPdfmonkeyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"current user", "pdfmonkey.get_current_user", nil, http.MethodGet, "/api/v1/current_user"},
		{"create document", "pdfmonkey.create_document", map[string]any{"documentTemplateId": "t1", "payload": map[string]any{"x": 1}}, http.MethodPost, "/api/v1/documents"},
		{"get document", "pdfmonkey.get_document", map[string]any{"documentId": "d1"}, http.MethodGet, "/api/v1/documents/d1"},
		{"get document card", "pdfmonkey.get_document_card", map[string]any{"documentId": "d1"}, http.MethodGet, "/api/v1/document_cards/d1"},
		{"list document cards", "pdfmonkey.list_document_cards", map[string]any{"status": "success"}, http.MethodGet, "/api/v1/document_cards"},
		{"get template", "pdfmonkey.get_document_template", map[string]any{"templateId": "t1"}, http.MethodGet, "/api/v1/document_templates/t1"},
		{"list template cards", "pdfmonkey.list_document_template_cards", map[string]any{"workspaceId": "w1"}, http.MethodGet, "/api/v1/document_template_cards"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPdfmonkeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("Authorization") != "Bearer pdfmonkeysecret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				_, _ = w.Write([]byte(`{"current_user":{"id":"u1"},"document":{"id":"d1"},"document_card":{"id":"d1"},"document_template":{"id":"t1"},"document_cards":[],"document_template_cards":[],"meta":{"current_page":1,"total_pages":1}}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pdfmonkeyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if result == nil {
				t.Fatal("nil result")
			}
		})
	}
}

func TestPdfmonkeyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPdfmonkeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad pdfmonkeysecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfmonkey.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfmonkey.create_document", Credentials: pdfmonkeyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfmonkey.list_document_template_cards", Credentials: pdfmonkeyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfmonkey.unknown", Credentials: pdfmonkeyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfmonkey.get_current_user", Credentials: pdfmonkeyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pdfmonkeysecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPdfmonkeyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdfmonkey.get_current_user", Credentials: pdfmonkeyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
