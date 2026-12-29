package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nocrmIOTestCredentials = `{"apiKey":"nocrm-secret","subdomain":"acme"}`

func newNocrmIOTestExecutor(t *testing.T, handler http.HandlerFunc) *nocrmIOExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNocrmIOExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNocrmIOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
		output string
	}{
		{"nocrm_io.list_teams", nil, http.MethodGet, "/api/v2/teams", "", nil, `[{"id":1}]`},
		{"nocrm_io.create_lead", map[string]any{"title": "Lead", "description": "Hello", "tags": []any{"vip"}, "userId": 3}, http.MethodPost, "/api/v2/leads", "", map[string]any{"title": "Lead", "description": "Hello", "tags": []any{"vip"}, "user_id": "3"}, `{"id":10}`},
		{"nocrm_io.duplicate_lead", map[string]any{"leadId": 10, "step": 2}, http.MethodPost, "/api/v2/leads/10/duplicate_lead", "", map[string]any{"step": "2"}, `{"id":11}`},
		{"nocrm_io.change_lead_status_to_standby", map[string]any{"leadId": 10, "days": 5, "activityId": 1}, http.MethodGet, "/api/simple/leads/10/standby", "activity_id=1&days=5", nil, `{"id":10}`},
		{"nocrm_io.change_lead_status_to_cancelled", map[string]any{"leadId": 10}, http.MethodGet, "/api/simple/leads/10/cancelled", "", nil, `{"id":10}`},
		{"nocrm_io.assign_lead_to_user", map[string]any{"leadId": 10, "userId": 3}, http.MethodPost, "/api/v2/leads/10/assign", "", map[string]any{"user_id": "3"}, `{"id":10}`},
		{"nocrm_io.add_tag_to_lead", map[string]any{"leadId": 10, "tag": "hot"}, http.MethodGet, "/api/simple/leads/10/add_tag", "tag=hot", nil, `{"id":10}`},
		{"nocrm_io.append_to_lead_description", map[string]any{"leadId": 10, "toAppend": " note"}, http.MethodGet, "/api/simple/leads/10/append_to_description", "to_append=+note", nil, `{"id":10}`},
		{"nocrm_io.delete_lead", map[string]any{"leadId": 10}, http.MethodDelete, "/api/v2/leads/10", "", nil, `{"id":10}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNocrmIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("x-api-key") != "nocrm-secret" {
					t.Errorf("missing x-api-key header")
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					wantJSON, _ := json.Marshal(tc.body)
					gotJSON, _ := json.Marshal(got)
					if string(gotJSON) != string(wantJSON) {
						t.Errorf("body = %s, want %s", gotJSON, wantJSON)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nocrmIOTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNocrmIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNocrmIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"nocrm-secret rejected"}`))
	})

	invalid := []struct {
		action string
		input  map[string]any
	}{
		{"nocrm_io.create_lead", map[string]any{"title": "x"}},
		{"nocrm_io.change_lead_status_to_standby", map[string]any{"leadId": 10, "days": 0}},
		{"nocrm_io.add_tag_to_lead", map[string]any{"leadId": 10}},
		{"nocrm_io.delete_lead", map[string]any{}},
	}
	for _, tc := range invalid {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: nocrmIOTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocrm_io.list_teams", Credentials: `{"apiKey":"nocrm-secret","subdomain":"bad/sub"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocrm_io.list_teams", Credentials: nocrmIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nocrm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocrm_io.unknown", Credentials: nocrmIOTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNocrmIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nocrm_io.list_teams", Credentials: nocrmIOTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
