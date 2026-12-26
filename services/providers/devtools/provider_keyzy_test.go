package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKeyzyExecutorLicenses(t *testing.T) {
	t.Parallel()
	const key = "keyzy-secret-789"
	var requests []string
	status := http.StatusOK
	body := `{"license":{"serial":"S1"}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewKeyzyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `","appId":"app-9"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.register_license",
		Credentials: credentials,
		Input:       map[string]any{"sku_number": "SKU", "name": "Alice", "email": "a@b.c", "type": "trial"},
	})
	if err != nil {
		t.Fatalf("register_license: %v", err)
	}
	if record := out.(map[string]any); record["license"] == nil {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[0], "POST /licenses/register") || !strings.Contains(requests[0], `"app_id":"app-9"`) ||
		!strings.Contains(requests[0], `"api_key":"`+key+`"`) {
		t.Fatalf("register request = %q", requests[0])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.get_license",
		Credentials: credentials,
		Input:       map[string]any{"serial": "S1"},
	}); err != nil {
		t.Fatalf("get_license: %v", err)
	}
	if !strings.Contains(requests[1], "GET /licenses/show-license/S1?") || !strings.Contains(requests[1], "app_id=app-9") {
		t.Fatalf("get_license request = %q", requests[1])
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.update_license_sku",
		Credentials: credentials,
		Input:       map[string]any{"serial": "S1", "current_sku_number": "OLD", "new_sku_number": "NEW"},
	}); err != nil {
		t.Fatalf("update_license_sku: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.update_license_time",
		Credentials: credentials,
		Input:       map[string]any{"serial": "S1", "end_at": float64(999)},
	}); err != nil {
		t.Fatalf("update_license_time: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.delete_license",
		Credentials: credentials,
		Input:       map[string]any{"serial": "S1", "type": "perpetual"},
	}); err != nil {
		t.Fatalf("delete_license: %v", err)
	}
	if !strings.Contains(requests[4], "DELETE /licenses/destroy-serial") {
		t.Fatalf("delete request = %q", requests[4])
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.get_license",
		Credentials: credentials,
		Input:       map[string]any{"serial": ".."},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.register_license",
		Credentials: credentials,
		Input:       map[string]any{"sku_number": "SKU", "type": "invalid"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyzy.get_license", Credentials: `{"apiKey":"` + key + `"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "keyzy.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.get_license",
		Credentials: credentials,
		Input:       map[string]any{"serial": "S1"},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"error":{"message":"bad `+key+`"}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.get_license",
		Credentials: credentials,
		Input:       map[string]any{"serial": "S1"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}

	status, body = http.StatusOK, `{"error":{"message":"license not found"}}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "keyzy.get_license",
		Credentials: credentials,
		Input:       map[string]any{"serial": "S1"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
