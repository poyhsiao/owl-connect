package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func commsPrivateNetworkTestContext() context.Context {
	return contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})
}

func newBarkTestExecutor(t *testing.T, handler http.HandlerFunc) (*barkExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBarkExecutor()
	executor.client = server.Client()

	return executor, fmt.Sprintf(`{"apiKey":"device-key","baseUrl":%q}`, server.URL)
}

func TestBarkPushNotifications(t *testing.T) {
	t.Parallel()

	var path string
	var body map[string]any
	executor, credentials := newBarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		body = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"code":200,"message":"success","timestamp":123}`)
	})

	out, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "bark.send_notification",
		Credentials: credentials,
		Input: map[string]any{
			"title": "hello", "body": "world", "level": "active", "badge": float64(2),
			"call": true, "autoCopy": true, "isArchive": false,
		},
	})
	if err != nil {
		t.Fatalf("send_notification: %v", err)
	}
	if path != "/push" || body["device_key"] != "device-key" || body["title"] != "hello" || body["body"] != "world" {
		t.Fatalf("path = %q, body = %#v", path, body)
	}
	if body["call"] != "1" || body["autoCopy"] != "1" || body["isArchive"] != "0" || body["badge"] != float64(2) {
		t.Fatalf("notification flags = %#v", body)
	}
	payload := out.(map[string]any)
	if payload["code"] != 200 || payload["message"] != "success" || payload["timestamp"] != 123 {
		t.Fatalf("payload = %#v", payload)
	}

	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "bark.send_batch_notifications",
		Credentials: credentials,
		Input:       map[string]any{"device_keys": []any{"a", "b"}, "body": "batch"},
	})
	if err != nil {
		t.Fatalf("send_batch_notifications: %v", err)
	}
	if _, ok := body["device_key"]; ok {
		t.Fatalf("batch body has device_key: %#v", body)
	}
	keys, _ := body["device_keys"].([]any)
	if len(keys) != 2 || keys[0] != "a" || body["body"] != "batch" {
		t.Fatalf("batch body = %#v", body)
	}

	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "bark.send_encrypted_notification",
		Credentials: credentials,
		Input:       map[string]any{"ciphertext": "cipher"},
	})
	if err != nil {
		t.Fatalf("send_encrypted_notification: %v", err)
	}
	if body["device_key"] != "device-key" || body["ciphertext"] != "cipher" {
		t.Fatalf("encrypted body = %#v", body)
	}
}

func TestBarkServerInfo(t *testing.T) {
	t.Parallel()

	executor, credentials := newBarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/info" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"version":"2.0"}`)
	})

	out, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "bark.get_server_info",
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_server_info: %v", err)
	}
	raw := out.(map[string]any)["raw"].(map[string]any)
	if raw["version"] != "2.0" {
		t.Fatalf("raw = %#v", raw)
	}
}

func TestBarkInputErrors(t *testing.T) {
	t.Parallel()

	executor, credentials := newBarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"bark.send_encrypted_notification", map[string]any{}},
		{"bark.send_batch_notifications", map[string]any{"device_keys": []any{}}},
	} {
		_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: credentials, Input: test.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBarkUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"bad"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{"rejected code", http.StatusOK, `{"code":400,"message":"rejected"}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, credentials := newBarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
				ActionID: "bark.send_notification", Credentials: credentials, Input: map[string]any{"body": "hi"},
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBarkCredentialErrors(t *testing.T) {
	t.Parallel()

	executor, _ := newBarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
			ActionID: "bark.send_notification", Credentials: credentials, Input: map[string]any{"body": "hi"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBarkRedirectClientRechecksTargets(t *testing.T) {
	t.Parallel()

	executor := NewBarkExecutor()
	client := executor.redirectClient(context.Background())
	private := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/internal", nil)
	if err := client.CheckRedirect(private, nil); err == nil {
		t.Fatal("redirect to private address was allowed")
	}
	public := httptest.NewRequest(http.MethodGet, "http://93.184.216.34/push", nil)
	if err := client.CheckRedirect(public, nil); err != nil {
		t.Fatalf("redirect to public address failed: %v", err)
	}
	if err := executor.redirectClient(commsPrivateNetworkTestContext()).CheckRedirect(private, nil); err != nil {
		t.Fatalf("private network redirect should be allowed: %v", err)
	}
}

func TestBarkUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBarkExecutor()
	_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{ActionID: "bark.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestBarkProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := NewBarkProxy().Proxy(commsPrivateNetworkTestContext(), contract.ProxyRequest{Path: "/push", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
