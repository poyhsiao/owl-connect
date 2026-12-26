package finance

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const omiseTestCredentials = `{"apiKey":"omise-secret"}`

var omiseTestAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte("omise-secret:"))

func newOmiseTestExecutor(t *testing.T, handler http.HandlerFunc) *omiseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOmiseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOmiseActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		form   string
		body   string
	}{
		{"omise.get_account", nil, http.MethodGet, "/account", "", "", `{"account":{"id":"acct_1"}}`},
		{"omise.get_balance", nil, http.MethodGet, "/balance", "", "", `{"balance":{"available":100}}`},
		{"omise.list_customers", map[string]any{"limit": 5, "order": "chronological"}, http.MethodGet, "/customers", "limit=5&order=chronological", "", `{"object":"list","data":[{"id":"cust_1"}]}`},
		{"omise.get_customer", map[string]any{"customer_id": "cust_1"}, http.MethodGet, "/customers/cust_1", "", "", `{"id":"cust_1"}`},
		{"omise.create_customer", map[string]any{"email": "ada@acme.com", "metadata": map[string]any{"plan": "pro"}}, http.MethodPost, "/customers", "", "email=ada%40acme.com&metadata%5Bplan%5D=pro", `{"id":"cust_1"}`},
		{"omise.update_customer", map[string]any{"customer_id": "cust_1", "email": "new@acme.com"}, http.MethodPatch, "/customers/cust_1", "", "email=new%40acme.com", `{"id":"cust_1"}`},
		{"omise.delete_customer", map[string]any{"customer_id": "cust_1"}, http.MethodDelete, "/customers/cust_1", "", "", `{"id":"cust_1","deleted":true}`},
		{"omise.list_charges", map[string]any{"limit": 2}, http.MethodGet, "/charges", "limit=2", "", `{"object":"list","data":[{"id":"chrg_1"}]}`},
		{"omise.get_charge", map[string]any{"charge_id": "chrg_1"}, http.MethodGet, "/charges/chrg_1", "", "", `{"id":"chrg_1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOmiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != omiseTestAuth {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				raw, _ := io.ReadAll(r.Body)
				if string(raw) != tc.form {
					t.Errorf("form = %q, want %q", string(raw), tc.form)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: omiseTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOmiseValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOmiseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"omise-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"omise.get_customer", nil},
		{"omise.create_customer", map[string]any{"metadata": "not an object"}},
		{"omise.update_customer", map[string]any{"customer_id": "cust_1"}},
		{"omise.list_charges", map[string]any{"limit": 0}},
		{"omise.list_charges", map[string]any{"order": "random"}},
		{"omise.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: omiseTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "omise.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "omise.get_account",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "omise.get_account",
		Credentials: omiseTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "omise-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
