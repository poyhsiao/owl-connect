package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const parallelTestCredentials = `{"apiKey":"parallel-secret"}`

func newParallelTestExecutor(t *testing.T, handler http.HandlerFunc) *parallelExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewParallelExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestParallelActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
		wantKey    string
	}{
		{action: "parallel.search", input: map[string]any{"search_queries": []any{"q1"}, "mode": "turbo"}, wantMethod: http.MethodPost, wantPath: "/v1/search", wantBody: map[string]any{"mode": "turbo"}, wantKey: "results"},
		{action: "parallel.extract", input: map[string]any{"urls": []any{"https://example.com"}}, wantMethod: http.MethodPost, wantPath: "/v1/extract", wantKey: "results"},
		{action: "parallel.create_task_run", input: map[string]any{"processor": "base", "input": map[string]any{"prompt": "hi"}, "parallel_beta": "search-v2"}, wantMethod: http.MethodPost, wantPath: "/v1/tasks/runs", wantKey: "run"},
		{action: "parallel.retrieve_task_run", input: map[string]any{"run_id": "RUN1"}, wantPath: "/v1/tasks/runs/RUN1", wantKey: "run"},
		{action: "parallel.retrieve_task_run_result", input: map[string]any{"run_id": "RUN1", "timeout": 120}, wantPath: "/v1/tasks/runs/RUN1/result", wantQuery: "timeout=120", wantKey: "output"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newParallelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "parallel-secret" {
					t.Errorf("api key = %q", got)
				}
				if tc.action == "parallel.create_task_run" && r.Header.Get("parallel-beta") != "search-v2" {
					t.Errorf("parallel-beta = %q", r.Header.Get("parallel-beta"))
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"results":[],"run":{"run_id":"RUN1"},"output":{"answer":"ok"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: parallelTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %q", out, tc.wantKey)
			}
		})
	}
}

func TestParallelValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newParallelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"parallel-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parallel.search", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parallel.search", Credentials: parallelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parallel.retrieve_task_run_result", Credentials: parallelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parallel.search", Credentials: parallelTestCredentials, Input: map[string]any{"search_queries": []any{"q"}}})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "parallel-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parallel.unknown", Credentials: parallelTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newParallelTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parallel.search", Credentials: parallelTestCredentials, Input: map[string]any{"search_queries": []any{"q"}}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
