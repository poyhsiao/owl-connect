package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pineconeTestCredentials = `{"apiKey":"pinecone-secret"}`

func newPineconeTestExecutor(t *testing.T, handler http.HandlerFunc) *pineconeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPineconeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPineconeActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantHost   bool
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "pinecone.list_indexes", wantPath: "/indexes",
			response: `{"indexes":[{"name":"docs"}]}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["indexes"].([]any)) != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pinecone.describe_index", input: map[string]any{"name": "docs"},
			wantPath: "/indexes/docs", response: `{"name":"docs","dimension":1536}`,
		},
		{
			action: "pinecone.create_index", input: map[string]any{"name": "docs", "cloud": "aws", "region": "us-east-1", "dimension": 1536},
			wantMethod: http.MethodPost, wantPath: "/indexes", response: `{"name":"docs"}`,
		},
		{
			action: "pinecone.configure_index", input: map[string]any{"name": "docs", "deletionProtection": "enabled"},
			wantMethod: http.MethodPatch, wantPath: "/indexes/docs", response: `{"name":"docs"}`,
		},
		{
			action: "pinecone.delete_index", input: map[string]any{"name": "docs"},
			wantMethod: http.MethodDelete, wantPath: "/indexes/docs", response: `{}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["accepted"] != true {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pinecone.get_index_stats", input: map[string]any{"indexHost": "https://index.example.com"},
			wantMethod: http.MethodPost, wantPath: "/describe_index_stats", wantHost: true,
			response: `{"totalVectorCount":10}`,
		},
		{
			action: "pinecone.upsert_vectors", input: map[string]any{"indexHost": "https://index.example.com", "vectors": []any{map[string]any{"id": "v1", "values": []any{0.1}}}},
			wantMethod: http.MethodPost, wantPath: "/vectors/upsert", wantHost: true,
			response: `{"upsertedCount":1}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["upsertedCount"] != float64(1) {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pinecone.query_vectors", input: map[string]any{"indexHost": "https://index.example.com", "topK": 3, "values": []any{0.1}},
			wantMethod: http.MethodPost, wantPath: "/query", wantHost: true,
			response: `{"matches":[{"id":"v1"}]}`,
		},
		{
			action: "pinecone.fetch_vectors", input: map[string]any{"indexHost": "https://index.example.com", "ids": []any{"v1"}},
			wantPath: "/vectors/fetch?ids=v1", wantHost: true,
			response: `{"vectors":{"v1":{"id":"v1"}}}`,
		},
		{
			action: "pinecone.list_vector_ids", input: map[string]any{"indexHost": "https://index.example.com", "limit": 10},
			wantPath: "/vectors/list?limit=10", wantHost: true,
			response: `{"vectors":["v1"]}`,
		},
		{
			action: "pinecone.delete_vectors", input: map[string]any{"indexHost": "https://index.example.com", "deleteAll": true},
			wantMethod: http.MethodPost, wantPath: "/vectors/delete", wantHost: true,
			response: `{}`,
		},
		{
			action: "pinecone.update_vector", input: map[string]any{"indexHost": "https://index.example.com", "id": "v1", "values": []any{0.2}},
			wantMethod: http.MethodPost, wantPath: "/vectors/update", wantHost: true,
			response: `{"matchedRecords":1}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPineconeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), method, tc.wantPath)
				}
				if r.Header.Get("api-key") != "pinecone-secret" || r.Header.Get("x-pinecone-api-version") != "2026-04" {
					t.Errorf("headers = %v", r.Header)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			input := tc.input
			if tc.wantHost {
				input = map[string]any{}
				for key, value := range tc.input {
					input[key] = value
				}
				input["indexHost"] = executor.baseURL
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pineconeTestCredentials, Input: input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPineconeErrors(t *testing.T) {
	t.Parallel()
	executor := newPineconeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad pinecone-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinecone.list_indexes", Credentials: pineconeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pinecone-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pinecone.list_indexes"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinecone.query_vectors", Credentials: pineconeTestCredentials,
		Input: map[string]any{"indexHost": "https://index.example.com", "topK": 3},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinecone.unknown", Credentials: pineconeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
