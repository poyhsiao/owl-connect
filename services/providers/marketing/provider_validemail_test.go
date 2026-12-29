package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const validemailTestCredentials = `{"apiKey":"validemail-secret"}`

func newValidemailTestExecutor(t *testing.T, handler http.HandlerFunc) *validemailExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewValidemailExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestValidemailActions(t *testing.T) {
	t.Parallel()

	executor := newValidemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("token"); got != "validemail-secret" {
			t.Errorf("token = %q", got)
		}
		switch r.URL.Path {
		case "/balance":
			_, _ = w.Write([]byte(`{"balance":100}`))
		case "/":
			if got := r.URL.Query().Get("email"); got != "a@b.c" {
				t.Errorf("email = %q", got)
			}
			_, _ = w.Write([]byte(`{"result":"valid"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	balance, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "validemail.get_balance", Credentials: validemailTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_balance: %v", err)
	}
	if result, ok := balance.(map[string]any); !ok || result["balance"] != float64(100) {
		t.Fatalf("get_balance output = %#v", balance)
	}

	verified, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "validemail.verify_email", Credentials: validemailTestCredentials,
		Input: map[string]any{"email": "a@b.c"},
	})
	if err != nil {
		t.Fatalf("verify_email: %v", err)
	}
	if result, ok := verified.(map[string]any); !ok || result["result"] != "valid" {
		t.Fatalf("verify_email output = %#v", verified)
	}
}

func TestValidemailValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newValidemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid validemail-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "validemail.get_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "validemail.verify_email", Credentials: validemailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "validemail.unknown", Credentials: validemailTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "validemail.get_balance", Credentials: validemailTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "validemail-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newValidemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "validemail.get_balance", Credentials: validemailTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
