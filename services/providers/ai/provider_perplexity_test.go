package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const perplexityTestCredentials = `{"apiKey":"perplexitysecret"}`

func newPerplexityTestExecutor(t *testing.T, handler http.HandlerFunc) *perplexityExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPerplexityExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPerplexityActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"list models", "perplexity.list_models", nil, http.MethodGet, "/v1/models"},
		{"search", "perplexity.search", map[string]any{"query": "Go"}, http.MethodPost, "/search"},
		{"chat completion", "perplexity.create_chat_completion", map[string]any{"model": "sonar", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, http.MethodPost, "/v1/sonar"},
		{"embeddings", "perplexity.create_embeddings", map[string]any{"model": "pplx-embed-v1-0.6b", "input": "hi", "dimensions": 256}, http.MethodPost, "/v1/embeddings"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPerplexityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if r.Header.Get("Authorization") != "Bearer perplexitysecret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				_, _ = w.Write([]byte(`{"data":[],"choices":[]}`))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: perplexityTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
		})
	}
}

func TestPerplexityValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPerplexityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad perplexitysecret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perplexity.list_models", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perplexity.create_chat_completion", Credentials: perplexityTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "perplexity.create_chat_completion", Credentials: perplexityTestCredentials,
		Input: map[string]any{"model": "sonar", "messages": []any{}, "stream": true},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "perplexity.create_embeddings", Credentials: perplexityTestCredentials,
		Input: map[string]any{"model": "pplx-embed-v1-0.6b", "input": "hi", "dimensions": 2000},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perplexity.unknown", Credentials: perplexityTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perplexity.list_models", Credentials: perplexityTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "perplexitysecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPerplexityTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "perplexity.list_models", Credentials: perplexityTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
