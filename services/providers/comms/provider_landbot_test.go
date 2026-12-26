package comms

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

func TestLandbotExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, authorization, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(raw)}
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"count":1,"results":[{"id":1}]}`)
	})
	executor := NewLandbotExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"
	credentials := `{"apiKey":"landbot-secret"}`

	for _, tc := range []struct {
		action, method, path, query, bodyField, want string
		input                                        map[string]any
	}{
		{"landbot.list_channels", http.MethodGet, "/channels/", "limit=10&type=whatsapp", "", "", map[string]any{"limit": float64(10), "type": "whatsapp"}},
		{"landbot.list_customers", http.MethodGet, "/customers/", "channel_id=5&limit=20", "", "", map[string]any{"channel_id": float64(5), "limit": float64(20)}},
		{"landbot.get_customer_messages", http.MethodGet, "/customers/42/messages/", "", "", "", map[string]any{"customer_id": float64(42)}},
		{"landbot.send_text", http.MethodPost, "/customers/42/send_text/", "", "message", "hello", map[string]any{"customer_id": float64(42), "message": "hello"}},
		{"landbot.set_customer_field", http.MethodPost, "/customers/42/fields/name/", "", "value", "Ada", map[string]any{"customer_id": float64(42), "field_name": "name", "type": "string", "value": "Ada"}},
	} {
		last = recorded{}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.query != tc.query || last.authorization != "Token landbot-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if tc.bodyField != "" {
			var body map[string]any
			_ = json.Unmarshal([]byte(last.body), &body)
			if body[tc.bodyField] != tc.want {
				t.Fatalf("%s body = %s", tc.action, last.body)
			}
		}
		if out.(map[string]any)["count"] != float64(1) {
			t.Fatalf("%s out = %#v", tc.action, out)
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"landbot.send_text", map[string]any{"customer_id": float64(42)}},
		{"landbot.send_text", map[string]any{"message": "hi"}},
		{"landbot.set_customer_field", map[string]any{"customer_id": float64(42), "field_name": "age", "type": "integer", "value": "bad"}},
		{"landbot.set_customer_field", map[string]any{"customer_id": float64(42), "field_name": "name", "type": "string", "value": float64(3)}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "landbot.list_channels"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "landbot.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"slow down landbot-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL+"/"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "landbot.list_channels", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "landbot-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
