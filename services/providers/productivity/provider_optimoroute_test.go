package productivity

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"testing"
)

func optimorouteTestExecutor(t *testing.T, handler http.HandlerFunc) *optimorouteExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOptimorouteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestOptimorouteExecutorCreateOrders(t *testing.T) {
	t.Parallel()
	var lastPath, lastQuery, lastBody string
	executor := optimorouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastPath, lastQuery, lastBody = r.URL.Path, r.URL.Query().Get("key"), string(body)
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		_, _ = io.WriteString(w, `{"success":true,"orders":[{"success":true,"id":"1","orderNo":"A-1"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "optimoroute.create_or_update_orders",
		Input:       map[string]any{"orders": []any{map[string]any{"orderNo": "A-1", "operation": "CREATE"}}},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/create_or_update_orders" || lastQuery != "secret" {
		t.Fatalf("request = %s %q", lastPath, lastQuery)
	}
	if lastBody != `{"orders":[{"operation":"CREATE","orderNo":"A-1"}]}` {
		t.Fatalf("body = %s", lastBody)
	}
	result := out.(map[string]any)
	if result["success"] != true || len(result["orders"].([]any)) != 1 {
		t.Fatalf("output = %#v", result)
	}
}

func TestOptimorouteExecutorGetAndDelete(t *testing.T) {
	t.Parallel()
	paths := make(map[string]string)
	executor := optimorouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		paths[r.URL.Path] = string(body)
		_, _ = io.WriteString(w, `{"success":true,"orders":[{"success":true,"orderNo":"A-1","data":{"orderNo":"A-1"}}]}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "optimoroute.get_orders",
		Input:       map[string]any{"orders": []any{map[string]any{"orderNo": "A-1"}}},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "optimoroute.delete_orders",
		Input:       map[string]any{"orders": []any{map[string]any{"id": "1"}}, "forceDelete": true},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if paths["/get_orders"] != `{"orders":[{"orderNo":"A-1"}]}` {
		t.Fatalf("get body = %s", paths["/get_orders"])
	}
	if paths["/delete_orders"] != `{"forceDelete":true,"orders":[{"id":"1"}]}` {
		t.Fatalf("delete body = %s", paths["/delete_orders"])
	}
}

func TestOptimorouteExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := optimorouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"optimoroute.create_or_update_orders", map[string]any{}},
		{"optimoroute.create_or_update_orders", map[string]any{"orders": []any{"not-object"}}},
		{"optimoroute.get_orders", map[string]any{"orders": []any{map[string]any{}}}},
		{"optimoroute.delete_orders", map[string]any{}},
		{"optimoroute.delete_orders", map[string]any{"orders": []any{map[string]any{"id": "1"}}, "forceDelete": "yes"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "optimoroute.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestOptimorouteExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"auth", http.StatusOK, `{"code":"AUTH_KEY_UNKNOWN","message":"bad key"}`, "provider_error"},
		{"connections", http.StatusOK, `{"code":"ERR_TOO_MANY_CONNECTIONS","message":"busy"}`, "rate_limited"},
		{"rate limited", http.StatusTooManyRequests, `{"message":"quota"}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := optimorouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "optimoroute.get_orders",
				Input:       map[string]any{"orders": []any{map[string]any{"id": "1"}}},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestOptimorouteExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := optimorouteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "optimoroute.get_orders",
			Input:       map[string]any{"orders": []any{map[string]any{"id": "1"}}},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
