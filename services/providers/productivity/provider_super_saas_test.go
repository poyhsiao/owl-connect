package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const superSaasTestCredentials = `{"apiKey":"saas-secret","values":{"accountName":"demo"}}`

func newSuperSaasTestExecutor(t *testing.T, handler http.HandlerFunc) *superSaasExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSuperSaasExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSuperSaasActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		wantKey   string
		payload   string
	}{
		{action: "super_saas.list_schedules", wantPath: "/api/schedules.json", wantKey: "schedules", payload: `[[1,"Main"]]`},
		{action: "super_saas.list_super_forms", wantPath: "/api/super_forms.json", wantKey: "superForms", payload: `[[2,"Form"]]`},
		{action: "super_saas.list_groups", wantPath: "/api/groups.json", wantKey: "groups", payload: `[[3,"Team"]]`},
		{action: "super_saas.list_resources", input: map[string]any{"schedule_id": "1"}, wantPath: "/api/resources.json", wantQuery: map[string]string{"schedule_id": "1"}, wantKey: "resources", payload: `[[4,"Room"]]`},
		{action: "super_saas.list_field_names", input: map[string]any{"schedule_id": "1"}, wantPath: "/api/field_list.json", wantQuery: map[string]string{"schedule_id": "1"}, wantKey: "fields", payload: `{"name":"Name"}`},
		{action: "super_saas.list_recent_changes", input: map[string]any{"schedule_id": "1"}, wantPath: "/api/changes/1.json", wantKey: "bookings", payload: `{"bookings":[{"id":1}],"slots":[]}`},
		{action: "super_saas.list_appointments", input: map[string]any{"schedule_id": "1", "from": "2026-01-01"}, wantPath: "/api/range/1.json", wantQuery: map[string]string{"from": "2026-01-01"}, wantKey: "bookings", payload: `{"bookings":[],"slots":[{"time":"10:00"}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSuperSaasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("api_key"); got != "saas-secret" {
					t.Errorf("api_key = %q", got)
				}
				if got := r.URL.Query().Get("account"); got != "demo" {
					t.Errorf("account = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.payload))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: superSaasTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %s", out, tc.wantKey)
			}
			if tc.wantKey == "bookings" {
				if record["raw"] == nil {
					t.Fatalf("output missing raw: %v", record)
				}
			}
		})
	}
}

func TestSuperSaasValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSuperSaasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"saas-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "super_saas.list_schedules", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "super_saas.list_schedules", Credentials: `{"apiKey":"saas-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "super_saas.list_appointments", Credentials: superSaasTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "super_saas.list_schedules", Credentials: superSaasTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "saas-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "super_saas.unknown", Credentials: superSaasTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSuperSaasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "super_saas.list_schedules", Credentials: superSaasTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
