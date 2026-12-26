package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fathomTestExecutor(t *testing.T, handler http.HandlerFunc) *fathomExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFathomExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fathomExecute(executor *fathomExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFathomExecutorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  map[string]string
		form   map[string]string
		body   string
	}{
		{"fathom.get_account", nil, http.MethodGet, "/v1/account", nil, nil, `{"object":"account","id":7}`},
		{"fathom.list_sites", map[string]any{"limit": 10}, http.MethodGet, "/v1/sites", map[string]string{"limit": "10"}, nil, `[{"id":"SITE"}]`},
		{"fathom.get_site", map[string]any{"site_id": "SITE/1"}, http.MethodGet, "/v1/sites/SITE%2F1", nil, nil, `{"id":"SITE/1"}`},
		{"fathom.create_site", map[string]any{"name": "Example", "sharing": "public"}, http.MethodPost, "/v1/sites", nil, map[string]string{"name": "Example", "sharing": "public"}, `{"id":"NEW"}`},
		{"fathom.update_site", map[string]any{"site_id": "SITE", "name": "Renamed"}, http.MethodPost, "/v1/sites/SITE", nil, map[string]string{"name": "Renamed"}, `{"id":"SITE"}`},
		{"fathom.list_events", map[string]any{"site_id": "SITE"}, http.MethodGet, "/v1/sites/SITE/events", nil, nil, `[{"id":"evt"}]`},
		{"fathom.get_event", map[string]any{"site_id": "SITE", "event_id": "evt/1"}, http.MethodGet, "/v1/sites/SITE/events/evt%2F1", nil, nil, `{"id":"evt/1"}`},
		{"fathom.create_event", map[string]any{"site_id": "SITE", "name": "Signup"}, http.MethodPost, "/v1/sites/SITE/events", nil, map[string]string{"name": "Signup"}, `{"id":"evt"}`},
		{"fathom.update_event", map[string]any{"site_id": "SITE", "event_id": "evt", "name": "Signup"}, http.MethodPost, "/v1/sites/SITE/events/evt", nil, map[string]string{"name": "Signup"}, `{"id":"evt"}`},
		{"fathom.list_milestones", map[string]any{"site_id": "SITE"}, http.MethodGet, "/v1/sites/SITE/milestones", nil, nil, `[{"id":"m1"}]`},
		{"fathom.get_milestone", map[string]any{"site_id": "SITE", "milestone_id": "m1"}, http.MethodGet, "/v1/sites/SITE/milestones/m1", nil, nil, `{"id":"m1"}`},
		{"fathom.create_milestone", map[string]any{"site_id": "SITE", "name": "Launch", "milestone_date": "2024-01-01"}, http.MethodPost, "/v1/sites/SITE/milestones", nil, map[string]string{"name": "Launch", "milestone_date": "2024-01-01"}, `{"id":"m1"}`},
		{"fathom.update_milestone", map[string]any{"site_id": "SITE", "milestone_id": "m1", "name": "Launch"}, http.MethodPost, "/v1/sites/SITE/milestones/m1", nil, map[string]string{"name": "Launch"}, `{"id":"m1"}`},
		{"fathom.run_aggregation", map[string]any{"entity": "pageview", "entity_id": "SITE", "aggregates": []any{"visits", "uniques"}, "filters": []any{map[string]any{"property": "pathname", "operator": "is", "value": "/"}}}, http.MethodGet, "/v1/aggregations", map[string]string{"entity": "pageview", "entity_id": "SITE", "aggregates": "visits,uniques", "filters": `[{"operator":"is","property":"pathname","value":"/"}]`}, nil, `[{"visits":3}]`},
		{"fathom.get_current_visitors", map[string]any{"site_id": "SITE", "detailed": true}, http.MethodGet, "/v1/current_visitors", map[string]string{"site_id": "SITE", "detailed": "true"}, nil, `{"total":5}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, auth string
			var query url.Values
			var form url.Values
			executor := fathomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth = r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization")
				query = r.URL.Query()
				if r.Method == http.MethodPost {
					if err := r.ParseForm(); err != nil {
						t.Errorf("parse form: %v", err)
					}
					form = r.PostForm
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			})

			out, err := fathomExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || auth != "Bearer secret" {
				t.Fatalf("request = %s %s auth=%q, want %s %s Bearer secret", method, path, auth, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if got := query.Get(key); got != want {
					t.Fatalf("query %s = %q, want %q", key, got, want)
				}
			}
			for key, want := range tc.form {
				if got := form.Get(key); got != want {
					t.Fatalf("form %s = %q, want %q", key, got, want)
				}
			}
			if out == nil {
				t.Fatal("output is nil")
			}
		})
	}
}

func TestFathomExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := fathomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"fathom.unknown", nil},
		{"fathom.get_site", nil},
		{"fathom.get_event", map[string]any{"site_id": "SITE"}},
		{"fathom.create_site", map[string]any{"sharing": "invalid"}},
		{"fathom.list_sites", map[string]any{"starting_after": "a", "ending_before": "b"}},
		{"fathom.list_sites", map[string]any{"limit": 101}},
		{"fathom.run_aggregation", map[string]any{"entity": "pageview"}},
		{"fathom.run_aggregation", map[string]any{"entity": "event", "site_id": "SITE"}},
		{"fathom.run_aggregation", map[string]any{"entity": "pageview", "entity_id": "SITE", "aggregates": []any{}}},
		{"fathom.get_current_visitors", nil},
	}
	for _, tc := range cases {
		_, err := fathomExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		code := contract.ErrInvalidInput.Code
		if tc.action == "fathom.unknown" {
			code = contract.ErrActionNotFound.Code
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestFathomExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := fathomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad token secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":"  "}`} {
		_, err := fathomExecute(executor, "fathom.get_account", nil, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := fathomExecute(executor, "fathom.get_account", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked in error: %v", err)
	}

	rateLimited := fathomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"too many"}`))
	})
	_, err = fathomExecute(rateLimited, "fathom.get_account", nil, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
