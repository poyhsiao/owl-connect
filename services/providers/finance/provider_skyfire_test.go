package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const skyfireTestCredentials = `{"apiKey":"skyfire-secret"}`

const skyfireTestService = `{"id":"svc1","name":"Service","type":"api","createdAt":"2026-01-01","updatedAt":"2026-01-02","tags":["t1"],"seller":{"id":"s1","name":"Seller"}}`

func newSkyfireTestExecutor(t *testing.T, handler http.HandlerFunc) *skyfireExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSkyfireExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSkyfireActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotBody string
	executor := newSkyfireTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("skyfire-api-key")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if gotPath == "/api/v1/tokens" {
			_, _ = w.Write([]byte(`{"token":"tok-123"}`))
			return
		}
		if strings.HasSuffix(gotPath, "/services") {
			_, _ = w.Write([]byte(`{"data":[` + skyfireTestService + `]}`))
			return
		}
		_, _ = w.Write([]byte(skyfireTestService))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyfire.get_all_services", Credentials: skyfireTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_all_services: %v", err)
	}
	if gotPath != "/api/v1/directory/services" || gotKey != "skyfire-secret" || len(out.(map[string]any)["services"].([]any)) != 1 {
		t.Fatalf("path=%s key=%s out=%#v", gotPath, gotKey, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyfire.get_service", Input: map[string]any{"serviceId": "svc1"}, Credentials: skyfireTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_service: %v", err)
	}
	if gotPath != "/api/v1/directory/services/svc1" || out.(map[string]any)["service"].(map[string]any)["name"] != "Service" {
		t.Fatalf("path=%s out=%#v", gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyfire.get_services_by_agent", Input: map[string]any{"agentId": "a1"}, Credentials: skyfireTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_services_by_agent: %v", err)
	}
	if gotPath != "/api/v1/directory/agents/a1/services" {
		t.Fatalf("path=%s", gotPath)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "skyfire.create_token",
		Input:       map[string]any{"type": "pay", "tokenAmount": "10", "sellerServiceId": "svc1", "buyerTag": "b1"},
		Credentials: skyfireTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_token: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/v1/tokens" || !strings.Contains(gotBody, `"tokenAmount":"10"`) || out.(map[string]any)["token"] != "tok-123" {
		t.Fatalf("method=%s path=%s body=%s out=%#v", gotMethod, gotPath, gotBody, out)
	}
}

func TestSkyfireValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSkyfireTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad skyfire-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyfire.create_token", Input: map[string]any{"type": "pay"}, Credentials: skyfireTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyfire.create_token", Input: map[string]any{"type": "pay", "tokenAmount": "10", "sellerServiceId": "s", "sellerDomainOrUrl": "d"}, Credentials: skyfireTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyfire.get_all_services", Credentials: skyfireTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "skyfire-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "skyfire.get_all_services", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "skyfire.unknown", Credentials: skyfireTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
