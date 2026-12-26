package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const lemonSqueezyTestCredentials = `{"apiKey":"lsq-secret"}`

func newLemonSqueezyTestExecutor(t *testing.T, handler http.HandlerFunc) *lemonSqueezyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLemonSqueezyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLemonSqueezyListAndRetrieve(t *testing.T) {
	t.Parallel()

	executor := newLemonSqueezyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer lsq-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch {
		case r.URL.Path == "/users/me":
			_, _ = io.WriteString(w, `{"data":{"id":"1","attributes":{"name":"Ada"}}}`)
		case r.URL.Path == "/stores" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"data":[{"id":"42","attributes":{"name":"Shop"}}],"meta":{"page":1}}`)
		case r.URL.Path == "/products":
			if r.URL.Query().Get("filter[store_id]") != "42" || r.URL.Query().Get("page[number]") != "2" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"p1","attributes":{"name":"Book"}}]}`)
		case r.URL.Path == "/customers/9":
			_, _ = io.WriteString(w, `{"data":{"id":"9","attributes":{"name":"Bob"}}}`)
		case r.URL.Path == "/webhooks/5" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, action := range []string{
		"lemon_squeezy.retrieve_authenticated_user", "lemon_squeezy.list_stores",
		"lemon_squeezy.list_products", "lemon_squeezy.retrieve_customer", "lemon_squeezy.delete_webhook",
	} {
		input := map[string]any{}
		switch action {
		case "lemon_squeezy.list_products":
			input["storeId"] = float64(42)
			input["pageNumber"] = float64(2)
		case "lemon_squeezy.retrieve_customer":
			input["customerId"] = "9"
		case "lemon_squeezy.delete_webhook":
			input["webhookId"] = "5"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: lemonSqueezyTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLemonSqueezyCreateCustomerAndWebhook(t *testing.T) {
	t.Parallel()

	var bodies []map[string]any
	executor := newLemonSqueezyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		_, _ = io.WriteString(w, `{"data":{"id":"new-1","attributes":{}}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lemon_squeezy.create_customer",
		Input:       map[string]any{"storeId": float64(42), "name": "Bob", "email": "bob@example.com"},
		Credentials: lemonSqueezyTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_customer: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lemon_squeezy.create_webhook",
		Input:       map[string]any{"storeId": float64(42), "url": "https://example.com/hook", "events": []any{"order_created"}, "secret": "whsec"},
		Credentials: lemonSqueezyTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_webhook: %v", err)
	}
	if len(bodies) != 2 || bodies[0]["data"].(map[string]any)["type"] != "customers" {
		t.Fatalf("bodies=%#v", bodies)
	}
	if bodies[1]["data"].(map[string]any)["type"] != "webhooks" {
		t.Fatalf("webhook body=%#v", bodies[1])
	}
}

func TestLemonSqueezyInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLemonSqueezyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"errors":[{"detail":"lsq-secret leaked"}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemon_squeezy.retrieve_store", Input: map[string]any{}, Credentials: lemonSqueezyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemon_squeezy.create_customer", Input: map[string]any{"storeId": float64(42)}, Credentials: lemonSqueezyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemon_squeezy.list_stores", Credentials: `{"apiKey":""}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lemon_squeezy.list_stores", Credentials: lemonSqueezyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lsq-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
