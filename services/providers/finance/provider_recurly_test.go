package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const recurlyTestCredentials = `{"apiKey":"recurly-secret"}`

func newRecurlyTestExecutor(t *testing.T, handler http.HandlerFunc) *recurlyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRecurlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRecurlyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
		list   bool
	}{
		{"recurly.list_accounts", map[string]any{"limit": 2}, http.MethodGet, "/accounts", "accounts", true},
		{"recurly.get_account", map[string]any{"accountId": "a1"}, http.MethodGet, "/accounts/a1", "account", false},
		{"recurly.create_account", map[string]any{"code": "c1"}, http.MethodPost, "/accounts", "account", false},
		{"recurly.update_account", map[string]any{"accountId": "a1", "email": "a@b.com"}, http.MethodPut, "/accounts/a1", "account", false},
		{"recurly.list_plans", nil, http.MethodGet, "/plans", "plans", true},
		{"recurly.get_plan", map[string]any{"planId": "p1"}, http.MethodGet, "/plans/p1", "plan", false},
		{"recurly.create_plan", map[string]any{"code": "p1", "name": "Plan", "currencies": []any{map[string]any{"currency": "USD", "unitAmount": 10}}}, http.MethodPost, "/plans", "plan", false},
		{"recurly.list_subscriptions", nil, http.MethodGet, "/subscriptions", "subscriptions", true},
		{"recurly.get_subscription", map[string]any{"subscriptionId": "s1"}, http.MethodGet, "/subscriptions/s1", "subscription", false},
		{"recurly.create_subscription", map[string]any{"planCode": "p1", "currency": "USD", "accountCode": "c1"}, http.MethodPost, "/subscriptions", "subscription", false},
	}

	for _, tc := range cases {
		executor := newRecurlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
				t.Errorf("%s: missing basic auth", tc.action)
			}
			if tc.action == "recurly.create_subscription" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				account, _ := body["account"].(map[string]any)
				if account["code"] != "c1" || body["plan_code"] != "p1" {
					t.Errorf("create_subscription body = %#v", body)
				}
			}
			w.Header().Set("content-type", "application/json")
			if tc.list {
				_, _ = w.Write([]byte(`{"data":[{"id":"1"}],"has_more":false,"next":null}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"1","code":"c1","name":"Plan"}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: recurlyTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRecurlyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRecurlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid recurly-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recurly.list_accounts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recurly.get_account", Credentials: recurlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recurly.create_subscription", Credentials: recurlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recurly.list_accounts", Credentials: recurlyTestCredentials})
	if err == nil || strings.Contains(err.Error(), "recurly-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recurly.unknown", Credentials: recurlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
