package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const planhatTestCredentials = `{"apiKey":"planhat-secret"}`

func newPlanhatTestExecutor(t *testing.T, handler http.HandlerFunc) *planhatExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlanhatExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlanhatActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "planhat.create_company", input: map[string]any{"name": "Acme"},
			wantMethod: http.MethodPost, wantPath: "/companies", response: `{"_id":"c1","name":"Acme"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["company"].(map[string]any)["id"] != "c1" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "planhat.update_company", input: map[string]any{"companyId": "c1", "name": "Acme 2"},
			wantMethod: http.MethodPut, wantPath: "/companies/c1", response: `{"_id":"c1","name":"Acme 2"}`,
		},
		{action: "planhat.get_company", input: map[string]any{"companyId": "c1"}, wantPath: "/companies/c1", response: `{"_id":"c1","name":"Acme"}`},
		{action: "planhat.list_companies", input: map[string]any{"limit": 5}, wantPath: "/companies", response: `[{"_id":"c1","name":"Acme"}]`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["count"] != 1 {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "planhat.create_enduser", input: map[string]any{"email": "a@example.com"},
			wantMethod: http.MethodPost, wantPath: "/endusers", response: `{"_id":"e1","email":"a@example.com"}`,
		},
		{
			action: "planhat.update_enduser", input: map[string]any{"enduserId": "e1", "name": "Alice"},
			wantMethod: http.MethodPut, wantPath: "/endusers/e1", response: `{"_id":"e1","name":"Alice"}`,
		},
		{action: "planhat.get_enduser", input: map[string]any{"enduserId": "e1"}, wantPath: "/endusers/e1", response: `{"_id":"e1","email":"a@example.com"}`},
		{action: "planhat.list_endusers", wantPath: "/endusers", response: `[{"_id":"e1","email":"a@example.com"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPlanhatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath || r.Header.Get("authorization") != "Bearer planhat-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: planhatTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPlanhatErrors(t *testing.T) {
	t.Parallel()
	executor := newPlanhatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad planhat-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planhat.list_companies", Credentials: planhatTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "planhat-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "planhat.list_companies"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planhat.get_company", Credentials: planhatTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "planhat.unknown", Credentials: planhatTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
