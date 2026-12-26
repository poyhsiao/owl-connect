package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func magileadsTestExecutor(t *testing.T, handler http.HandlerFunc) *magileadsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMagileadsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMagileadsExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := magileadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Header.Get("X-API-Key") != "secret" {
			t.Errorf("x-api-key = %q", r.Header.Get("X-API-Key"))
		}
		_, _ = io.WriteString(w, `{"id":42,"name":"list"}`)
	})
	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"magileads.list_contact_lists", nil, "GET /contact-lists"},
		{"magileads.get_contact_list", map[string]any{"contact_list_id": 42}, "GET /contact-lists/42"},
		{"magileads.create_contact_list", map[string]any{"name": "VIP"}, "POST /contact-lists"},
		{"magileads.update_contact_list", map[string]any{"contact_list_id": 42, "name": "VIP2"}, "PUT /contact-lists/42"},
		{"magileads.delete_contact_list", map[string]any{"contact_list_id": 42}, "DELETE /contact-lists/42"},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if strings.Join(calls, ",") != "GET /contact-lists,GET /contact-lists/42,POST /contact-lists,PUT /contact-lists/42,DELETE /contact-lists/42" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestMagileadsExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := magileadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "magileads.list_contact_lists", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"magileads.get_contact_list", nil, "invalid_input"},
		{"magileads.delete_contact_list", map[string]any{"contact_list_id": "x"}, "invalid_input"},
		{"magileads.create_contact_list", nil, "invalid_input"},
		{"magileads.update_contact_list", map[string]any{"name": "VIP"}, "invalid_input"},
		{"magileads.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = magileadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "magileads.list_contact_lists", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
