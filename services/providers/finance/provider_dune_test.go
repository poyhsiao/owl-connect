package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const duneCredentials = `{"apiKey":"dune-secret"}`

func newDuneTestExecutor(t *testing.T, handler http.HandlerFunc) *DuneExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DuneExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDuneActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   string
		body    string
		payload string
	}{
		{
			name: "list queries", action: "dune.list_queries", input: map[string]any{"limit": 10, "offset": 0},
			method: http.MethodGet, path: "/queries", query: "limit=10&offset=0", payload: `{"queries":[]}`,
		},
		{
			name: "get query", action: "dune.get_query", input: map[string]any{"queryId": 42},
			method: http.MethodGet, path: "/query/42", payload: `{"query_id":42}`,
		},
		{
			name: "execute query", action: "dune.execute_query",
			input:  map[string]any{"queryId": 42, "performance": "medium", "queryParameters": map[string]any{"a": "b"}},
			method: http.MethodPost, path: "/query/42/execute",
			body: `{"performance":"medium","query_parameters":{"a":"b"}}`, payload: `{"execution_id":"e1"}`,
		},
		{
			name: "get latest query result", action: "dune.get_latest_query_result",
			input:  map[string]any{"queryId": 42, "limit": 5, "sortBy": "a DESC", "allowPartialResults": true},
			method: http.MethodGet, path: "/query/42/results",
			query: "allow_partial_results=true&limit=5&sort_by=a+DESC", payload: `{"result":{"rows":[]}}`,
		},
		{
			name: "get execution status", action: "dune.get_execution_status", input: map[string]any{"executionId": "e/1"},
			method: http.MethodGet, path: "/execution/e%2F1/status", payload: `{"state":"QUERY_STATE_COMPLETED"}`,
		},
		{
			name: "get execution result", action: "dune.get_execution_result",
			input:  map[string]any{"executionId": "e1", "columns": "a,b"},
			method: http.MethodGet, path: "/execution/e1/results", query: "columns=a%2Cb", payload: `{"result":{"rows":[]}}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDuneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("x-dune-api-key") != "dune-secret" {
					t.Errorf("x-dune-api-key = %q", r.Header.Get("x-dune-api-key"))
				}
				if tc.body != "" {
					var got, want any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Errorf("decode: %v", err)
					}
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Fatal(err)
					}
					gotJSON, _ := json.Marshal(got)
					wantJSON, _ := json.Marshal(want)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: duneCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("out = %#v", out)
			}
		})
	}
}

func TestDuneValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDuneTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow dune-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"dune.get_query", nil},
		{"dune.execute_query", nil},
		{"dune.execute_query", map[string]any{"queryId": 42, "performance": "huge"}},
		{"dune.get_execution_status", nil},
		{"dune.get_execution_result", nil},
		{"dune.get_latest_query_result", nil},
		{"dune.list_queries", map[string]any{"limit": "10"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: duneCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dune.list_queries", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dune.list_queries", Credentials: duneCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dune-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad dune-secret"}`))
	})
	errorExecutor := &DuneExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dune.list_queries", Credentials: duneCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dune-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dune.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
