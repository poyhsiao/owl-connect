package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pickyAssistTestCredentials = `{"apiKey":"pickysecret"}`

func newPickyAssistTestExecutor(t *testing.T, handler http.HandlerFunc) *pickyAssistExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPickyAssistExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPickyAssistActions(t *testing.T) {
	t.Parallel()

	executor := newPickyAssistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path == "/check-balance" {
			_, _ = w.Write([]byte(`{"status":100,"balance":10}`))
			return
		}
		if r.URL.Path == "/push" {
			_, _ = w.Write([]byte(`{"status":100,"message":"sent"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})

	balance, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "picky_assist.get_balance", Credentials: pickyAssistTestCredentials,
	})
	if err != nil || balance.(map[string]any)["balance"] != float64(10) {
		t.Fatalf("get_balance = %v, err = %v", balance, err)
	}

	sent, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "picky_assist.send_messages", Credentials: pickyAssistTestCredentials,
		Input: map[string]any{"application": 1, "data": []any{map[string]any{"number": "123", "message": "hi"}}},
	})
	if err != nil || sent.(map[string]any)["status"] != float64(100) {
		t.Fatalf("send_messages = %v, err = %v", sent, err)
	}
}

func TestPickyAssistValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPickyAssistTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":403,"message":"bad pickysecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "picky_assist.get_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "picky_assist.send_messages", Credentials: pickyAssistTestCredentials,
		Input: map[string]any{"data": []any{map[string]any{"number": "123"}}},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "picky_assist.unknown", Credentials: pickyAssistTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "picky_assist.get_balance", Credentials: pickyAssistTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "pickysecret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
