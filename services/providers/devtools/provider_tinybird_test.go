package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tinybirdTestCredentials = `{"apiKey":"tinybird-secret"}`

func newTinybirdTestExecutor(t *testing.T, handler http.HandlerFunc) *tinybirdExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTinybirdExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTinybirdActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "tinybird.run_sql_query", input: map[string]any{"q": "SELECT 1", "explain": true}, wantMethod: http.MethodPost, wantPath: "/v0/sql", wantBody: map[string]any{"q": "SELECT 1", "explain": true}},
		{action: "tinybird.run_pipe_endpoint", input: map[string]any{"pipeName": "my_pipe", "parameters": map[string]any{"limit": float64(5)}}, wantMethod: http.MethodGet, wantPath: "/v0/pipes/my_pipe.json", wantQuery: map[string]string{"limit": "5"}},
		{action: "tinybird.list_data_sources", input: map[string]any{"attrs": "name"}, wantMethod: http.MethodGet, wantPath: "/v0/datasources", wantQuery: map[string]string{"attrs": "name"}},
		{action: "tinybird.get_data_source", input: map[string]any{"name": "events"}, wantMethod: http.MethodGet, wantPath: "/v0/datasources/events"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTinybirdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tinybird-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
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
				_, _ = w.Write([]byte(`{"data":[{"id":1}],"name":"events"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tinybirdTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTinybirdValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTinybirdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"tinybird-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinybird.list_data_sources", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinybird.run_sql_query", Credentials: tinybirdTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinybird.list_data_sources", Credentials: tinybirdTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tinybird-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinybird.unknown", Credentials: tinybirdTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
