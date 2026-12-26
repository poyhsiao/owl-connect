package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pilvioTestCredentials = `{"apiKey":"pilvio-secret"}`

func newPilvioTestExecutor(t *testing.T, handler http.HandlerFunc) *pilvioExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPilvioExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPilvioActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery string
		response  string
		check     func(t *testing.T, out any)
	}{
		{
			action: "pilvio.get_current_user", wantPath: "/user-resource/user",
			response: `{"id":7,"name":"Alice","profile_data":{"email":"alice@example.com"}}`,
			check: func(t *testing.T, out any) {
				user := out.(map[string]any)["user"].(map[string]any)
				if user["id"] != float64(7) || user["email"] != "alice@example.com" {
					t.Fatalf("user = %v", user)
				}
			},
		},
		{
			action: "pilvio.list_locations", wantPath: "/config/locations",
			response: `[{"slug":"nyc","display_name":"New York"}]`,
			check: func(t *testing.T, out any) {
				locations := out.(map[string]any)["locations"].([]any)
				if len(locations) != 1 || locations[0].(map[string]any)["slug"] != "nyc" {
					t.Fatalf("locations = %v", locations)
				}
			},
		},
		{
			action: "pilvio.list_virtual_machines", input: map[string]any{"locationSlug": "nyc/1"},
			wantPath: "/nyc%2F1/user-resource/vm/list",
			response: `[{"id":9,"name":"vm-1"}]`,
			check: func(t *testing.T, out any) {
				vms := out.(map[string]any)["virtualMachines"].([]any)
				if len(vms) != 1 || vms[0].(map[string]any)["name"] != "vm-1" {
					t.Fatalf("virtualMachines = %v", vms)
				}
			},
		},
		{
			action: "pilvio.list_billing_accounts", input: map[string]any{"showShadow": true},
			wantPath: "/payment/billing_account/list", wantQuery: "show_shadow=1",
			response: `[{"id":3,"title":"Main"}]`,
		},
		{
			action: "pilvio.get_billing_account", input: map[string]any{"billingAccountId": 3},
			wantPath: "/payment/billing_account", wantQuery: "billing_account_id=3",
			response: `{"id":3,"title":"Main"}`,
			check: func(t *testing.T, out any) {
				account := out.(map[string]any)["billingAccount"].(map[string]any)
				if account["title"] != "Main" {
					t.Fatalf("billingAccount = %v", account)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPilvioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.EscapedPath() != tc.wantPath || r.Header.Get("apikey") != "pilvio-secret" {
					t.Errorf("request = %s %s apikey=%q", r.Method, r.URL.EscapedPath(), r.Header.Get("apikey"))
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pilvioTestCredentials, Input: tc.input,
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

func TestPilvioErrors(t *testing.T) {
	t.Parallel()
	executor := newPilvioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid pilvio-secret key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pilvio.get_current_user", Credentials: pilvioTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pilvio-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pilvio.get_current_user"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pilvio.get_billing_account", Credentials: pilvioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pilvio.unknown", Credentials: pilvioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
