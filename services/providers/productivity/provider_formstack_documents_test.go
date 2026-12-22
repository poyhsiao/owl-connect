package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestFormstackDocumentsRequests(t *testing.T) {
	t.Parallel()
	var method, path, query, body string
	response := `[{"id":1}]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		if user, pass, ok := r.BasicAuth(); !ok || user != "key" || pass != "secret" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		_, _ = io.WriteString(w, response)
	})
	executor := &formstackDocumentsExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"apiKey":"key","apiSecret":"secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "formstack_documents.list_documents",
		Input:       map[string]any{"search": "invoice", "folder": "billing"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list documents: %v", err)
	}
	if method != http.MethodGet || path != "/documents" || query != "folder=billing&search=invoice" {
		t.Fatalf("request = %s %s?%s", method, path, query)
	}
	if documents, _ := out.(map[string]any)["documents"].([]any); len(documents) != 1 {
		t.Fatalf("out = %#v", out)
	}

	response = `[{"name":"field"}]`
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "formstack_documents.get_document_fields",
		Input:       map[string]any{"document_id": "abc", "attributes": true},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("get fields: %v", err)
	}
	if path != "/documents/abc/fields" || query != "attributes=1" {
		t.Fatalf("request = %s %s?%s", method, path, query)
	}

	response = `{"id":{"value":1}}`
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "formstack_documents.update_document",
		Input:       map[string]any{"document_id": "abc", "name": "renamed"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatalf("body: %v", err)
	}
	if method != http.MethodPut || path != "/documents/abc" || sent["name"] != "renamed" || sent["document_id"] != nil {
		t.Fatalf("request = %s %s body=%v", method, path, sent)
	}

	response = `{"success":1}`
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "formstack_documents.delete_document",
		Input:       map[string]any{"document_id": "abc"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if out.(map[string]any)["deleted"] != true {
		t.Fatalf("out = %#v", out)
	}
}

func TestFormstackDocumentsValidatesInput(t *testing.T) {
	t.Parallel()
	executor := NewFormstackDocumentsExecutor()
	credentials := `{"apiKey":"key","apiSecret":"secret"}`
	tests := []struct {
		action string
		input  map[string]any
	}{
		{"formstack_documents.create_document", map[string]any{"type": "html"}},
		{"formstack_documents.create_document", map[string]any{"type": "html", "html": "<p>x</p>", "file_url": "https://example.com/x"}},
		{"formstack_documents.create_document", map[string]any{"type": "pdf"}},
		{"formstack_documents.create_document", map[string]any{"type": "pdf", "file_url": "https://example.com/x", "html": "<p>x</p>"}},
		{"formstack_documents.update_document", map[string]any{"document_id": "abc"}},
	}
	for _, tt := range tests {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tt.action, Input: tt.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFormstackDocumentsErrorsAndIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusUnauthorized
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"bad credential"}`)
	})
	executor := &formstackDocumentsExecutor{client: server.Client(), baseURL: server.URL}
	credentials := `{"apiKey":"key","apiSecret":"secret"}`

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "formstack_documents.list_documents",
		Input:       map[string]any{},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.QueryIdentity(context.Background(), credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
