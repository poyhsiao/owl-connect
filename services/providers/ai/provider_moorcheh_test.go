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

const moorchehTestCredentials = `{"apiKey":"moorcheh-secret"}`

func newMoorchehTestExecutor(t *testing.T, handler http.HandlerFunc) *moorchehExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMoorchehExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMoorchehActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantBody             map[string]any
		wantQuery            string
	}{
		{"moorcheh.create_text_namespace", http.MethodPost, "/namespaces", map[string]any{"namespace_name": "docs"}, map[string]any{"namespace_name": "docs", "type": "text"}, ""},
		{"moorcheh.list_namespaces", http.MethodGet, "/namespaces", map[string]any{}, nil, ""},
		{"moorcheh.upload_text_documents", http.MethodPost, "/namespaces/docs/documents", map[string]any{"namespace_name": "docs", "documents": []any{map[string]any{"id": "d1", "text": "hi"}}}, map[string]any{"documents": []any{map[string]any{"id": "d1", "text": "hi"}}}, ""},
		{"moorcheh.get_documents", http.MethodPost, "/namespaces/docs/documents/get", map[string]any{"namespace_name": "docs", "ids": []any{"d1"}}, map[string]any{"ids": []any{"d1"}}, ""},
		{"moorcheh.fetch_text_data", http.MethodGet, "/namespaces/docs/documents/fetch-text-data", map[string]any{"namespace_name": "docs", "limit": 5}, nil, "limit=5"},
		{"moorcheh.delete_documents", http.MethodPost, "/namespaces/docs/documents/delete", map[string]any{"namespace_name": "docs", "ids": []any{"d1"}}, map[string]any{"ids": []any{"d1"}}, ""},
		{"moorcheh.search_text", http.MethodPost, "/search", map[string]any{"query": "hello", "namespaces": []any{"docs"}, "top_k": 3}, map[string]any{"query": "hello", "namespaces": []any{"docs"}, "top_k": 3}, ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth, gotQuery string
			var gotBody map[string]any
			executor := newMoorchehTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"namespaces":[]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: moorchehTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "moorcheh-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if tc.wantQuery != "" && !strings.Contains(gotQuery, tc.wantQuery) {
				t.Errorf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			for key := range tc.wantBody {
				if _, ok := gotBody[key]; !ok {
					t.Errorf("body missing %q: %#v", key, gotBody)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestMoorchehValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMoorchehTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied moorcheh-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moorcheh.create_text_namespace", Input: map[string]any{"namespace_name": "bad/name"}, Credentials: moorchehTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moorcheh.search_text", Input: map[string]any{"namespaces": []any{"docs"}}, Credentials: moorchehTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moorcheh.list_namespaces", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moorcheh.unknown", Credentials: moorchehTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moorcheh.list_namespaces", Credentials: moorchehTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "moorcheh-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
