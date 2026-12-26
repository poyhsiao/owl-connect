package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGorgiasTestExecutor(t *testing.T, handler http.HandlerFunc) (*gorgiasExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGorgiasExecutor()
	executor.client = server.Client()
	return executor, `{"apiKey":"test-key","email":"a@example.com","domain":"acme"}`
}

func TestGorgiasActions(t *testing.T) {
	t.Parallel()
	var gotAuth, gotHost, gotQuery string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotHost, gotQuery = r.Header.Get("Authorization"), r.Host, r.URL.RawQuery
		_, _ = w.Write([]byte(`{"data":[{"id":1}],"meta":{"total":1}}`))
	})
	executor := NewGorgiasExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	credentials := `{"apiKey":"test-key","email":"a@example.com","domain":"acme"}`
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gorgias.list_tickets", Input: map[string]any{"limit": float64(2)}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_tickets: %v", err)
	}
	if gotAuth != "Basic YUBleGFtcGxlLmNvbTp0ZXN0LWtleQ==" || gotQuery != "limit=2" {
		t.Fatalf("auth=%q query=%q", gotAuth, gotQuery)
	}
	if out.(map[string]any)["data"].([]any)[0].(map[string]any)["id"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}
	_ = gotHost
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gorgias.get_ticket", Input: map[string]any{"ticketId": float64(7)}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_ticket: %v", err)
	}
}

func TestGorgiasValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	executor := NewGorgiasExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	credentials := `{"apiKey":"test-key","email":"a@example.com","domain":"acme"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gorgias.list_tickets", Input: map[string]any{"limit": float64(2)}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gorgias.list_tickets", Input: map[string]any{"orderBy": "unknown"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}", "{\"apiKey\":\"test-key\"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gorgias.list_tickets", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gorgias.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
