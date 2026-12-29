package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const salesforceTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newSalesforceTestExecutor(t *testing.T, handler http.HandlerFunc) *SalesforceExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSalesforceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSalesforceActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "salesforce.describe_invocable_action", input: map[string]any{"actionName": "sample", "category": "sample"}},
		{action: "salesforce.describe_list_view", input: map[string]any{"listViewId": "sample", "objectName": "sample"}},
		{action: "salesforce.cancel_bulk_job", input: map[string]any{"handle": map[string]any{"x": "y"}}},
		{action: "salesforce.clone_report", input: map[string]any{"reportId": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newSalesforceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: salesforceTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestSalesforceTokenExchange(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("unexpected token exchange form: %v", r.Form)
			}
			if r.Form.Get("client_id") != "client-id" || r.Form.Get("client_secret") != "client-secret" {
				t.Errorf("unexpected client credentials: %v", r.Form)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer minted-secret" {
			t.Errorf("missing exchanged bearer auth: %q", r.Header.Get("authorization"))
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	executor := NewSalesforceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "salesforce.describe_invocable_action",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
		Input:       map[string]any{"actionName": "sample", "category": "sample"},
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
	record, ok := result.(map[string]any)
	if !ok || record["ok"] != true {
		t.Fatalf("token exchange result = %#v", result)
	}

	badServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_description":"client-secret rejected"}`))
	})
	bad := NewSalesforceExecutor()
	bad.client, bad.baseURL = badServer.Client(), badServer.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "salesforce.describe_invocable_action",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + badServer.URL + `/oauth/token"}`,
		Input:       map[string]any{"actionName": "sample", "category": "sample"},
	})
	if err == nil || strings.Contains(err.Error(), "client-secret") {
		t.Fatalf("token exchange error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestSalesforceValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSalesforceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesforce.describe_invocable_action", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesforce.describe_invocable_action", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesforce.cancel_bulk_job", Credentials: salesforceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesforce" + ".unknown", Credentials: salesforceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSalesforceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesforce.describe_invocable_action", Credentials: salesforceTestCredentials, Input: map[string]any{"actionName": "sample", "category": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newSalesforceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesforce.describe_invocable_action", Credentials: salesforceTestCredentials, Input: map[string]any{"actionName": "sample", "category": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
