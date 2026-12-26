package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const talenoxTestCredentials = `{"apiKey":"tn-secret"}`

func newTalenoxTestExecutor(t *testing.T, handler http.HandlerFunc) *talenoxExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTalenoxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTalenoxActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		list     bool
	}{
		{action: "talenox.list_company_settings", wantPath: "/company_settings"},
		{action: "talenox.list_branches", wantPath: "/branches", list: true},
		{action: "talenox.get_branch", input: map[string]any{"id": 12}, wantPath: "/branches/12"},
		{action: "talenox.list_employees", wantPath: "/employees", list: true},
		{action: "talenox.get_employee", input: map[string]any{"id": 3}, wantPath: "/employees/3"},
		{action: "talenox.list_working_days", wantPath: "/working_days", list: true},
		{action: "talenox.get_working_day", input: map[string]any{"id": 4}, wantPath: "/working_days/4"},
		{action: "talenox.list_working_hours", wantPath: "/working_hours", list: true},
		{action: "talenox.get_working_hour", input: map[string]any{"id": 5}, wantPath: "/working_hours/5"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTalenoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tn-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.list {
					_, _ = w.Write([]byte(`[{"id":1}]`))
					return
				}
				_, _ = w.Write([]byte(`{"id":1}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: talenoxTestCredentials, Input: tc.input,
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

func TestTalenoxValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTalenoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tn-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talenox.list_branches", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talenox.get_branch", Credentials: talenoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talenox.list_branches", Credentials: talenoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tn-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "talenox.unknown", Credentials: talenoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
