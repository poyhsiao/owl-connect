package comms

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGotifyTestExecutor(t *testing.T, handler http.HandlerFunc) (*gotifyExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGotifyExecutor()
	executor.client = server.Client()

	return executor, `{"apiKey":"test-key","baseUrl":"` + server.URL + `"}`
}

func TestGotifySendMessage(t *testing.T) {
	t.Parallel()

	var gotKey, gotBody string
	executor, credentials := newGotifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/message" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		gotKey = r.Header.Get("X-Gotify-Key")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"id":1,"appid":2,"message":"hello","date":"2026-01-01","title":"Hi","priority":5}`))
	})

	out, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID:    "gotify.send_message",
		Input:       map[string]any{"message": "hello", "title": "Hi", "priority": float64(5)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}
	if gotKey != "test-key" {
		t.Errorf("key = %q", gotKey)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("body = %q: %v", gotBody, err)
	}
	if body["message"] != "hello" || body["title"] != "Hi" || body["priority"] != float64(5) {
		t.Fatalf("body = %#v", body)
	}
	if out.(map[string]any)["id"] != float64(1) {
		t.Fatalf("out = %#v", out)
	}
}

func TestGotifyHealthAndVersion(t *testing.T) {
	t.Parallel()

	executor, credentials := newGotifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"health":"green","database":"ok"}`))
		case "/version":
			_, _ = w.Write([]byte(`{"version":"2.0","commit":"abc","buildDate":"2026-01-01"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, action := range []string{"gotify.get_health", "gotify.get_version"} {
		out, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{ActionID: action, Credentials: credentials})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if len(out.(map[string]any)) == 0 {
			t.Fatalf("%s returned empty response", action)
		}
	}
}

func TestGotifyValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()

	executor, credentials := newGotifyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errorDescription":"invalid token test-key"}`))
	})

	_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID: "gotify.send_message", Input: map[string]any{"message": "hello"}, Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "test-key") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{
		ActionID: "gotify.send_message", Input: map[string]any{"priority": "high"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	for _, creds := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"k"}`, `{"apiKey":"k","baseUrl":"https://user:pass@example.com"}`} {
		_, err := executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{ActionID: "gotify.send_message", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(commsPrivateNetworkTestContext(), contract.ExecuteRequest{ActionID: "gotify.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
