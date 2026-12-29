package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const moonclerkTestCredentials = `{"apiKey":"moonclerk-secret"}`

func newMoonclerkTestExecutor(t *testing.T, handler http.HandlerFunc) *moonclerkExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMoonclerkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMoonclerkActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, field, query string
		input                      map[string]any
	}{
		{"moonclerk.list_forms", "/forms", "forms", "count=10", map[string]any{"count": 10}},
		{"moonclerk.get_form", "/forms/1", "form", "", map[string]any{"id": 1}},
		{"moonclerk.list_customers", "/customers", "customers", "form_id=2&status=active", map[string]any{"form_id": 2, "status": "active"}},
		{"moonclerk.get_customer", "/customers/5", "customer", "", map[string]any{"id": 5}},
		{"moonclerk.list_payments", "/payments", "payments", "customer_id=3", map[string]any{"customer_id": 3}},
		{"moonclerk.get_payment", "/payments/9", "payment", "", map[string]any{"id": 9}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotQuery, gotAuth, gotAccept string
			executor := newMoonclerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
				gotAuth, gotAccept = r.Header.Get("Authorization"), r.Header.Get("Accept")
				if tc.field == "form" || tc.field == "customer" || tc.field == "payment" {
					_, _ = io.WriteString(w, `{"`+tc.field+`":{}}`)
				} else {
					_, _ = io.WriteString(w, `{"`+tc.field+`":[]}`)
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: moonclerkTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotQuery != tc.query || gotAuth != "Token token=moonclerk-secret" || gotAccept != moonclerkVersionHeader {
				t.Errorf("request = %s?%s auth=%q accept=%q", gotPath, gotQuery, gotAuth, gotAccept)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.field] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMoonclerkValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMoonclerkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"denied moonclerk-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moonclerk.get_form", Input: map[string]any{}, Credentials: moonclerkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moonclerk.get_form", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moonclerk.unknown", Credentials: moonclerkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moonclerk.list_forms", Credentials: moonclerkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "moonclerk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
