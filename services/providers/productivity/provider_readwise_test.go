package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const readwiseTestCredentials = `{"apiKey":"readwise-secret"}`

func newReadwiseTestExecutor(t *testing.T, handler http.HandlerFunc) *readwiseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewReadwiseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestReadwiseActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
	}{
		{"readwise.create_highlights", map[string]any{"highlights": []any{map[string]any{"text": "hi"}}}, http.MethodPost, "/v2/highlights/", "books"},
		{"readwise.export_highlights", map[string]any{"updatedAfter": "2026-01-01"}, http.MethodGet, "/v2/export/", "books"},
		{"readwise.list_books", map[string]any{"pageSize": 3}, http.MethodGet, "/v2/books/", "books"},
		{"readwise.list_documents", map[string]any{"tag": "go"}, http.MethodGet, "/v3/list/", "documents"},
		{"readwise.save_document", map[string]any{"url": "https://example.com"}, http.MethodPost, "/v3/save/", "document"},
		{"readwise.update_document", map[string]any{"documentId": "doc-1", "title": "New"}, http.MethodPatch, "/v3/update/doc-1/", "document"},
	}

	for _, tc := range cases {
		executor := newReadwiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("Authorization") != "Token readwise-secret" {
				t.Errorf("%s: missing token auth", tc.action)
			}
			if tc.action == "readwise.list_books" && r.URL.Query().Get("page_size") != "3" {
				t.Errorf("page_size = %q", r.URL.Query().Get("page_size"))
			}
			if tc.action == "readwise.save_document" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["url"] != "https://example.com" {
					t.Errorf("save_document body = %#v", body)
				}
			}
			w.Header().Set("content-type", "application/json")
			if tc.action == "readwise.create_highlights" {
				_, _ = w.Write([]byte(`[{"user_book_id":1,"title":"Book"}]`))
			} else if tc.key == "document" {
				_, _ = w.Write([]byte(`{"document":{"id":"doc-1","title":"Doc"}}`))
			} else {
				_, _ = w.Write([]byte(`{"count":1,"results":[{"id":1,"title":"Book"}]}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: readwiseTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if _, ok := record[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestReadwiseValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newReadwiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/books/" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"invalid readwise-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readwise.list_books", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readwise.save_document", Credentials: readwiseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readwise.create_highlights", Credentials: readwiseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readwise.list_books", Credentials: readwiseTestCredentials})
	if err == nil || strings.Contains(err.Error(), "readwise-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readwise.list_books", Credentials: readwiseTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readwise.unknown", Credentials: readwiseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
