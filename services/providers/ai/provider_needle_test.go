package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const needleTestCredentials = `{"apiKey":"needle-secret"}`

func newNeedleTestExecutor(t *testing.T, handler http.HandlerFunc) *needleExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNeedleExecutor()
	executor.client, executor.baseURL, executor.searchBaseURL = server.Client(), server.URL, server.URL

	return executor
}

func TestNeedleActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotKey string
	var gotBody map[string]any
	executor := newNeedleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("X-Api-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		if gotPath == "/api/v1/collections/c1/stats" {
			_, _ = io.WriteString(w, `{"result":{"data_stats":[],"chunks_count":1}}`)
			return
		}
		_, _ = io.WriteString(w, `{"result":[{"id":"c1","name":"Docs"}]}`)
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"needle.list_collections", http.MethodGet, "/api/v1/collections", map[string]any{}},
		{"needle.create_collection", http.MethodPost, "/api/v1/collections", map[string]any{"name": "Docs"}},
		{"needle.get_collection", http.MethodGet, "/api/v1/collections/c1", map[string]any{"collection_id": "c1"}},
		{"needle.get_collection_stats", http.MethodGet, "/api/v1/collections/c1/stats", map[string]any{"collection_id": "c1"}},
		{"needle.list_collection_files", http.MethodGet, "/api/v1/collections/c1/files", map[string]any{"collection_id": "c1"}},
		{"needle.add_files_to_collection", http.MethodPost, "/api/v1/collections/c1/files", map[string]any{
			"collection_id": "c1", "files": []any{map[string]any{"name": "a.txt", "url": "https://example.com/a.txt"}},
		}},
		{"needle.search_collection", http.MethodPost, "/api/v1/collections/c1/search", map[string]any{
			"collection_id": "c1", "text": "hello", "top_k": float64(5),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: needleTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotKey != "needle-secret" || out == nil {
				t.Errorf("got %s %s key=%q out=%#v", gotMethod, gotPath, gotKey, out)
			}
		})
	}
}

func TestNeedleErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newNeedleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad needle-secret"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "needle.get_collection", Credentials: needleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "needle.add_files_to_collection",
		Input:       map[string]any{"collection_id": "c1", "files": []any{map[string]any{"name": "a", "url": "http://127.0.0.1/a"}}},
		Credentials: needleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "needle.list_collections", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "needle.unknown", Credentials: needleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "needle.list_collections", Credentials: needleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "needle-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
