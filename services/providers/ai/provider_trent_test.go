package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const trentTestCredentials = `{"apiKey":"secret"}`

func newTrentTestExecutor(t *testing.T, handler http.HandlerFunc) *TrentExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &TrentExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestTrentSendChatJSON(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newTrentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "secret" {
			t.Errorf("Authorization = %q, want %q", got, "secret")
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream, application/json" {
			t.Errorf("Accept = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		w.Header().Set("x-trent-api-key-expires-in", "172800")
		_, _ = io.WriteString(w, `{"content":"hello","thread_id":"thread-1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "trent.send_chat",
		Credentials: trentTestCredentials,
		Input: map[string]any{
			"message":     "audit this",
			"context":     "ctx",
			"thread_id":   "thread-0",
			"client_info": map[string]any{"client_type": "custom", "client_version": ""},
		},
	})
	if err != nil {
		t.Fatalf("send_chat: %v", err)
	}

	if request["message"] != "audit this" || request["context"] != "ctx" || request["thread_id"] != "thread-0" || request["stream"] != true {
		t.Errorf("request = %#v", request)
	}
	clientInfo := request["client_info"].(map[string]any)
	if clientInfo["client_type"] != "custom" || clientInfo["client_version"] != "1.0" {
		t.Errorf("client_info = %#v", clientInfo)
	}

	record := out.(map[string]any)
	if record["content"] != "hello" || record["thread_id"] != "thread-1" {
		t.Errorf("output = %#v", record)
	}
	if warning, _ := record["expiration_warning"].(string); warning == "" {
		t.Errorf("expiration_warning = %#v", record["expiration_warning"])
	}
	if raw := record["raw"].([]any); len(raw) != 1 {
		t.Errorf("raw = %#v", raw)
	}
}

func TestTrentSendChatSSE(t *testing.T) {
	t.Parallel()

	executor := newTrentTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"content\":\"hel\"}\r\n\n")
		_, _ = io.WriteString(w, "data: {\"delta\":{\"content\":\"lo\"},\"thread_id\":\"thread-2\"}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "trent.send_chat",
		Credentials: trentTestCredentials,
		Input:       map[string]any{"message": "hi"},
	})
	if err != nil {
		t.Fatalf("send_chat: %v", err)
	}
	record := out.(map[string]any)
	if record["content"] != "hello" || record["thread_id"] != "thread-2" {
		t.Errorf("output = %#v", record)
	}
	if raw := record["raw"].([]any); len(raw) != 2 {
		t.Errorf("raw = %#v", raw)
	}
}

func TestTrentExpirationWarning(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		headers map[string]string
		want    any
	}{
		{"trusted guidance", map[string]string{"x-trent-api-key-expired-key-guidance": "https://app.trent.ai/renew"}, "Trent API key has expired. Renew at: https://app.trent.ai/renew"},
		{"untrusted guidance", map[string]string{"x-trent-api-key-expired-key-guidance": "https://evil.test/renew"}, "Trent API key has expired. Renew at: " + trentRenewalURL},
		{"out of range", map[string]string{"x-trent-api-key-expires-in": "999999"}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newTrentTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				for name, value := range test.headers {
					w.Header().Set(name, value)
				}
				_, _ = io.WriteString(w, `{"content":"ok"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "trent.send_chat",
				Credentials: trentTestCredentials,
				Input:       map[string]any{"message": "hi"},
			})
			if err != nil {
				t.Fatalf("send_chat: %v", err)
			}
			if got := out.(map[string]any)["expiration_warning"]; got != test.want {
				t.Errorf("expiration_warning = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestTrentErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"detail":"bad body"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newTrentTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "trent.send_chat",
				Credentials: trentTestCredentials,
				Input:       map[string]any{"message": "hi"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestTrentInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newTrentTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "trent.send_chat",
		Credentials: trentTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "trent.send_chat",
			Credentials: credentials,
			Input:       map[string]any{"message": "hi"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestTrentUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newTrentTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trent.other", Credentials: trentTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
