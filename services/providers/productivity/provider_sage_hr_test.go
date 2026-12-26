package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sageHrTestCredentials = `{"apiKey":"sage-secret","domain":"acme"}`

func newSageHrTestExecutor(t *testing.T, handler http.HandlerFunc) *sageHrExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSageHrExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestSageHrActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
	}{
		{
			action: "sage_hr.list_employees", input: map[string]any{"page": 2, "includeTeamHistory": true},
			wantPath: "/employees", wantQuery: map[string]string{"page": "2", "include_team_history": "true"},
			response: `{"employees":[{"id":1}],"meta":{"total":1}}`,
		},
		{
			action: "sage_hr.get_employee", input: map[string]any{"employeeId": "1"},
			wantPath: "/employees/1", response: `{"id":1,"name":"Ada"}`,
		},
		{
			action: "sage_hr.list_teams", wantPath: "/teams",
			response: `{"teams":[{"id":5,"name":"Ops"}]}`,
		},
		{
			action: "sage_hr.list_time_off_requests", input: map[string]any{"from": "2026-01-01", "to": "2026-01-10"},
			wantPath: "/time-off/requests", wantQuery: map[string]string{"from": "2026-01-01", "to": "2026-01-10"},
			response: `{"time_off_requests":[]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSageHrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath || r.Header.Get("x-auth-token") != "sage-secret" {
					t.Errorf("request = %s %s token=%q", r.Method, r.URL.Path, r.Header.Get("x-auth-token"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sageHrTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if len(out.(map[string]any)) == 0 {
				t.Fatalf("empty result")
			}
		})
	}
}

func TestSageHrValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSageHrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"sage-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sage_hr.list_teams", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sage_hr.get_employee", Credentials: sageHrTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sage_hr.list_time_off_requests", Credentials: sageHrTestCredentials,
		Input: map[string]any{"from": "2026-01-01", "to": "2026-05-01"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sage_hr.list_teams", Credentials: sageHrTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sage-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sage_hr.unknown", Credentials: sageHrTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = NewSageHrExecutor().Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sage_hr.list_teams", Credentials: `{"apiKey":"sage-secret","domain":"bad domain!"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
}
