package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pingbellTestCredentials = `{"apiKey":"pingbell-secret"}`

func newPingbellTestExecutor(t *testing.T, handler http.HandlerFunc) *pingbellExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPingbellExecutor()
	executor.client, executor.baseURL, executor.webhookBaseURL = server.Client(), server.URL, server.URL
	return executor
}

func TestPingbellActions(t *testing.T) {
	t.Parallel()
	executor := newPingbellTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/userPingbells":
			if r.Header.Get("x-api-key") != "pingbell-secret" {
				t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
			}
			_, _ = w.Write([]byte(`[{"id":"s1","name":"Sales"}]`))
		case "/log":
			if r.Method != http.MethodPost || r.URL.Query().Get("id") != "s1" || r.URL.Query().Get("amount") != "42" {
				t.Errorf("request = %s %s", r.Method, r.URL.RequestURI())
			}
			_, _ = w.Write([]byte(`OK`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingbell.list_sources", Credentials: pingbellTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_sources: %v", err)
	}
	sources := out.(map[string]any)["sources"].([]any)
	if len(sources) != 1 || sources[0].(map[string]any)["name"] != "Sales" {
		t.Fatalf("sources = %v", sources)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingbell.ring_source", Credentials: pingbellTestCredentials,
		Input: map[string]any{"sourceId": "s1", "amount": 42},
	})
	if err != nil {
		t.Fatalf("ring_source: %v", err)
	}
	if out.(map[string]any)["status"] != "OK" {
		t.Fatalf("out = %v", out)
	}
}

func TestPingbellErrors(t *testing.T) {
	t.Parallel()
	executor := newPingbellTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`pingbell-secret rejected`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingbell.list_sources", Credentials: pingbellTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pingbell-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pingbell.list_sources"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingbell.ring_source", Credentials: pingbellTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pingbell.unknown", Credentials: pingbellTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
