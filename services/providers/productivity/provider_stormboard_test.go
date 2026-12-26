package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const stormboardTestCredentials = `{"apiKey":"storm-secret"}`

func newStormboardTestExecutor(t *testing.T, handler http.HandlerFunc) *stormboardExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStormboardExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStormboardActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery string
		response  string
		wantKey   string
	}{
		{action: "stormboard.get_profile", wantPath: "/users/profile", response: `{"profile":{"id":1}}`, wantKey: "profile"},
		{action: "stormboard.list_storms", input: map[string]any{"team": 4, "status": "active", "results": 10}, wantPath: "/storms/list", wantQuery: "results=10&status=active&team=4", response: `{"hasmore":true,"storms":[{"id":1}]}`, wantKey: "storms"},
		{action: "stormboard.get_storm", input: map[string]any{"stormId": 7}, wantPath: "/storms/7", response: `{"storm":{"id":7}}`, wantKey: "storm"},
		{action: "stormboard.get_storm_access", input: map[string]any{"stormId": 7}, wantPath: "/storms/7/access", response: `{"administrator":true,"type":"owner"}`, wantKey: "access"},
		{action: "stormboard.list_storm_ideas", input: map[string]any{"stormId": 7, "lastModifiedMin": "2026-01-01"}, wantPath: "/storms/7/ideas", wantQuery: "lastModifiedMin=2026-01-01", response: `{"ideas":[{"id":1}]}`, wantKey: "ideas"},
		{action: "stormboard.list_storm_users", input: map[string]any{"stormId": 7}, wantPath: "/storms/7/users", response: `{"users":[{"id":1}]}`, wantKey: "users"},
		{action: "stormboard.list_storm_connectors", input: map[string]any{"stormId": 7}, wantPath: "/storms/7/connectors", response: `{"connectors":[{"id":1}]}`, wantKey: "connectors"},
		{action: "stormboard.list_storm_tags", input: map[string]any{"stormId": 7}, wantPath: "/storms/7/tags", response: `{"tags":[{"id":1}]}`, wantKey: "tags"},
		{action: "stormboard.list_template_categories", wantPath: "/templates/categories", response: `{"categories":[{"name":"Planning"}]}`, wantKey: "categories"},
		{action: "stormboard.list_templates", input: map[string]any{"category": "Planning"}, wantPath: "/templates/Planning", response: `{"templates":{"a":1}}`, wantKey: "templates"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStormboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "storm-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: stormboardTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := record[tc.wantKey]; !ok {
				t.Fatalf("output missing %s: %v", tc.wantKey, record)
			}
		})
	}
}

func TestStormboardValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStormboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"storm-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stormboard.get_profile", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stormboard.get_storm", Credentials: stormboardTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stormboard.get_profile", Credentials: stormboardTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "storm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stormboard.unknown", Credentials: stormboardTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStormboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stormboard.get_profile", Credentials: stormboardTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
