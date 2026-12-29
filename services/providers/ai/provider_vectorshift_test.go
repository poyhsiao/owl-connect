package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vectorshiftTestCredentials = `{"apiKey":"vectorshift-secret"}`

func newVectorshiftTestExecutor(t *testing.T, handler http.HandlerFunc) *vectorshiftExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVectorshiftExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestVectorshiftActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, response, wantKey string
		input                                   map[string]any
	}{
		{action: "vectorshift.list_pipelines", method: http.MethodGet, path: "/pipelines", response: `{"status":"success","object_ids":["p1"],"objects":[{"id":"p1"}]}`, wantKey: "pipeline_ids",
			input: map[string]any{"verbose": true}},
		{action: "vectorshift.get_pipeline", method: http.MethodGet, path: "/pipeline", response: `{"status":"success","object":{"id":"p1"}}`, wantKey: "pipeline",
			input: map[string]any{"id": "p1"}},
		{action: "vectorshift.run_pipeline", method: http.MethodPost, path: "/pipeline/p1/run", response: `{"result":"ok"}`, wantKey: "result",
			input: map[string]any{"pipeline_id": "p1", "inputs": map[string]any{"q": "hi"}}},
		{action: "vectorshift.bulk_run_pipeline", method: http.MethodPost, path: "/pipeline/p1/bulk_run", response: `{"results":[]}`, wantKey: "results",
			input: map[string]any{"pipeline_id": "p1", "runs": []any{map[string]any{"inputs": map[string]any{"q": "hi"}}}}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVectorshiftTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer vectorshift-secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: vectorshiftTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestVectorshiftValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVectorshiftTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid vectorshift-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectorshift.list_pipelines", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectorshift.get_pipeline", Credentials: vectorshiftTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectorshift.run_pipeline", Credentials: vectorshiftTestCredentials,
		Input: map[string]any{"pipeline_id": "p1", "inputs": map[string]any{"doc": map[string]any{"type": "file"}}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectorshift.unknown", Credentials: vectorshiftTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectorshift.list_pipelines", Credentials: vectorshiftTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "vectorshift-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVectorshiftTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vectorshift.list_pipelines", Credentials: vectorshiftTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
