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

const dumplingaiCredentials = `{"apiKey":"dumpling-secret"}`

func newDumplingaiTestExecutor(t *testing.T, handler http.HandlerFunc) *DumplingaiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DumplingaiExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDumplingaiActions(t *testing.T) {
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
			name: "get balance", action: "dumplingai.get_balance",
			method: http.MethodGet, path: "/api/v2/balance", payload: `{"balance":10}`,
		},
		{
			name: "search catalog", action: "dumplingai.search_catalog",
			input:  map[string]any{"prompt": "scrape", "limit": 5, "type": "capability"},
			method: http.MethodPost, path: "/api/v2/search",
			body: `{"limit":5,"prompt":"scrape","type":"capability"}`, payload: `{"results":[]}`,
		},
		{
			name: "get catalog details", action: "dumplingai.get_catalog_details",
			input:  map[string]any{"id": "c1", "type": "capability", "includeRelated": true},
			method: http.MethodPost, path: "/api/v2/details",
			body: `{"id":"c1","includeRelated":true,"type":"capability"}`, payload: `{"id":"c1"}`,
		},
		{
			name: "run", action: "dumplingai.run",
			input:  map[string]any{"type": "capability", "id": "c1", "input": map[string]any{"url": "https://example.com"}},
			method: http.MethodPost, path: "/api/v2/run",
			body: `{"id":"c1","input":{"url":"https://example.com"},"type":"capability"}`, payload: `{"data":"ok"}`,
		},
		{
			name: "list usage", action: "dumplingai.list_usage",
			input:  map[string]any{"page": 2, "limit": 10, "status": "success"},
			method: http.MethodGet, path: "/api/v2/usage", query: "limit=10&page=2&status=success",
			payload: `{"items":[]}`,
		},
		{
			name: "list transactions", action: "dumplingai.list_transactions",
			input:  map[string]any{"page": 1, "limit": 20},
			method: http.MethodGet, path: "/api/v2/transactions", query: "limit=20&page=1",
			payload: `{"items":[]}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDumplingaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("request = %s %s?%s, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Bearer dumpling-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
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
				ActionID: tc.action, Credentials: dumplingaiCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("out = %#v", out)
			}
			if len(record) == 0 {
				t.Fatalf("empty response for %s", tc.action)
			}
		})
	}
}

func TestDumplingaiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDumplingaiTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow dumpling-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"dumplingai.search_catalog", nil},
		{"dumplingai.get_catalog_details", map[string]any{"id": "c1"}},
		{"dumplingai.get_catalog_details", map[string]any{"id": "c1", "type": "bad"}},
		{"dumplingai.run", map[string]any{"type": "capability", "id": "c1"}},
		{"dumplingai.list_usage", map[string]any{"page": "2"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: dumplingaiCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "dumplingai.get_balance", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dumplingai.get_balance", Credentials: dumplingaiCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "dumpling-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad dumpling-secret"}`))
	})
	errorExecutor := &DumplingaiExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dumplingai.get_balance", Credentials: dumplingaiCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dumpling-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "dumplingai.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
