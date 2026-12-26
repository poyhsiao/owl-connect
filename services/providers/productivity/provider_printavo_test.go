package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const printavoTestCredentials = `{"apiKey":"printavo-secret","email":"ops@example.com"}`

func newPrintavoTestExecutor(t *testing.T, handler http.HandlerFunc) *printavoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPrintavoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPrintavoActions(t *testing.T) {
	t.Parallel()

	actions := []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"printavo.identify", map[string]any{}, "user"},
		{"printavo.get_account", map[string]any{}, "account"},
		{"printavo.list_contacts", map[string]any{"first": 5, "query": "ada"}, "contacts"},
		{"printavo.list_customers", map[string]any{"first": 5}, "customers"},
		{"printavo.list_orders", map[string]any{"first": 5, "statusIds": []any{"1"}}, "orders"},
		{"printavo.list_tasks", map[string]any{"completed": true}, "tasks"},
	}
	for _, tc := range actions {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPrintavoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodPost || r.URL.Path != "" && r.URL.Path != "/" {
					t.Errorf("%s %s, want POST /", r.Method, r.URL.Path)
				}
				if r.Header.Get("token") != "printavo-secret" || r.Header.Get("email") != "ops@example.com" {
					t.Error("missing token or email header")
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode: %v", err)
				}
				if query, ok := body["query"].(string); !ok || !strings.Contains(query, tc.field) {
					t.Errorf("GraphQL query missing %s: %v", tc.field, body["query"])
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":{"user":{"id":"u1","account":{"id":"a1"}},"account":{"id":"a1"},"contacts":{"pageInfo":{"hasNextPage":false,"hasPreviousPage":false},"nodes":[]},"customers":{"pageInfo":{"hasNextPage":false,"hasPreviousPage":false},"nodes":[]},"orders":{"pageInfo":{"hasNextPage":false,"hasPreviousPage":false},"nodes":[]},"tasks":{"pageInfo":{"hasNextPage":false,"hasPreviousPage":false},"nodes":[]}}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: printavoTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestPrintavoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPrintavoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"printavo-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printavo.list_contacts", Input: map[string]any{"first": 5, "last": 5}, Credentials: printavoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printavo.get_account", Credentials: `{"apiKey":"printavo-secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printavo.get_account", Credentials: printavoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "printavo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printavo.unknown", Credentials: printavoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	gql := newPrintavoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errors":[{"message":"printavo-secret: bad field"}]}`))
	})
	_, err = gql.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "printavo.get_account", Credentials: printavoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "printavo-secret") {
		t.Fatalf("secret leaked in GraphQL error: %v", err)
	}
}
