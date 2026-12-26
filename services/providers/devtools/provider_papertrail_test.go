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

const papertrailTestCredentials = `{"apiKey":"papertrail-secret"}`

func newPapertrailTestExecutor(t *testing.T, handler http.HandlerFunc) *papertrailExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPapertrailExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPapertrailActions(t *testing.T) {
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
		{action: "papertrail.search_events", input: map[string]any{"query": "error", "limit": 10}, wantPath: "/events/search.json", wantQuery: "limit=10&q=error", wantKey: "events"},
		{action: "papertrail.list_systems", wantPath: "/systems.json", wantKey: "systems"},
		{action: "papertrail.list_groups", wantPath: "/groups.json", wantKey: "groups"},
		{action: "papertrail.list_saved_searches", wantPath: "/searches.json", wantKey: "savedSearches"},
		{action: "papertrail.create_saved_search", input: map[string]any{"name": "Errors", "query": "error", "groupId": 3}, wantMethod: http.MethodPost, wantPath: "/searches.json", wantBody: map[string]any{"name": "Errors", "query": "error", "group_id": float64(3)}, wantKey: "savedSearch"},
		{action: "papertrail.update_saved_search", input: map[string]any{"id": 7, "name": "Errors", "query": "error"}, wantMethod: http.MethodPut, wantPath: "/searches/7.json", wantKey: "savedSearch"},
		{action: "papertrail.delete_saved_search", input: map[string]any{"id": 7}, wantMethod: http.MethodDelete, wantPath: "/searches/7.json", wantKey: "message"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPapertrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-papertrail-token"); got != "papertrail-secret" {
					t.Errorf("token = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					search, _ := body["search"].(map[string]any)
					for key, want := range tc.wantBody {
						if search[key] != want {
							t.Errorf("body.search[%s] = %v, want %v", key, search[key], want)
						}
					}
				}
				if tc.wantPath == "/events/search.json" {
					_, _ = w.Write([]byte(`{"events":[],"min_id":"1","max_id":"2"}`))
					return
				}
				if strings.HasPrefix(tc.wantPath, "/searches") && method == http.MethodDelete {
					_, _ = w.Write([]byte(`{"message":"Saved search deleted"}`))
					return
				}
				if tc.wantPath == "/searches.json" && method == http.MethodGet {
					_, _ = w.Write([]byte(`[{"id":1}]`))
					return
				}
				if tc.wantPath == "/systems.json" || tc.wantPath == "/groups.json" {
					_, _ = w.Write([]byte(`[{"id":1}]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":7,"name":"Errors"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: papertrailTestCredentials, Input: tc.input,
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

func TestPapertrailValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPapertrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"papertrail-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "papertrail.list_systems", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "papertrail.create_saved_search", Credentials: papertrailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "papertrail.delete_saved_search", Credentials: papertrailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "papertrail.list_systems", Credentials: papertrailTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "papertrail-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "papertrail.unknown", Credentials: papertrailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPapertrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "papertrail.list_systems", Credentials: papertrailTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
