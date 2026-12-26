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

const pagerdutyTestCredentials = `{"apiKey":"pagerduty-secret"}`

func newPagerdutyTestExecutor(t *testing.T, handler http.HandlerFunc) *pagerdutyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPagerdutyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPagerdutyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantFrom   string
		wantBody   map[string]any
	}{
		{action: "pagerduty.get_current_user", wantPath: "/users/me"},
		{action: "pagerduty.list_incidents", input: map[string]any{"statuses": []any{"triggered"}, "limit": 10}, wantPath: "/incidents", wantQuery: "limit=10&statuses%5B%5D=triggered"},
		{action: "pagerduty.get_incident", input: map[string]any{"incident_id": "P1"}, wantPath: "/incidents/P1"},
		{action: "pagerduty.update_incident", input: map[string]any{"incident_id": "P1", "from": "a@example.com", "incident": map[string]any{"priority": "P2"}}, wantMethod: http.MethodPut, wantPath: "/incidents/P1", wantFrom: "a@example.com", wantBody: map[string]any{"incident": map[string]any{"priority": "P2"}}},
		{action: "pagerduty.acknowledge_incident", input: map[string]any{"incident_id": "P1", "from": "a@example.com"}, wantMethod: http.MethodPut, wantPath: "/incidents/P1", wantFrom: "a@example.com", wantBody: map[string]any{"incident": map[string]any{"status": "acknowledged"}}},
		{action: "pagerduty.resolve_incident", input: map[string]any{"incident_id": "P1", "from": "a@example.com", "resolution": "fixed"}, wantMethod: http.MethodPut, wantPath: "/incidents/P1", wantFrom: "a@example.com", wantBody: map[string]any{"incident": map[string]any{"status": "resolved", "resolution": "fixed"}}},
		{action: "pagerduty.list_on_calls", input: map[string]any{"user_ids": []any{"U1"}}, wantPath: "/oncalls", wantQuery: "user_ids%5B%5D=U1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPagerdutyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Token token=pagerduty-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("Accept"); got != "application/vnd.pagerduty+json;version=2" {
					t.Errorf("accept = %q", got)
				}
				if tc.wantFrom != "" && r.Header.Get("From") != tc.wantFrom {
					t.Errorf("from = %q", r.Header.Get("From"))
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					incident, _ := body["incident"].(map[string]any)
					for key, want := range tc.wantBody["incident"].(map[string]any) {
						if incident[key] != want {
							t.Errorf("body.incident[%s] = %v, want %v", key, incident[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"user":{"id":"U1"},"incident":{"id":"P1"},"incidents":[],"oncalls":[],"limit":25,"offset":0,"more":false}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pagerdutyTestCredentials, Input: tc.input,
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

func TestPagerdutyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPagerdutyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"pagerduty-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pagerduty.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pagerduty.get_incident", Credentials: pagerdutyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pagerduty.acknowledge_incident", Credentials: pagerdutyTestCredentials, Input: map[string]any{"incident_id": "P1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pagerduty.get_current_user", Credentials: pagerdutyTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pagerduty-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pagerduty.unknown", Credentials: pagerdutyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPagerdutyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pagerduty.get_current_user", Credentials: pagerdutyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
