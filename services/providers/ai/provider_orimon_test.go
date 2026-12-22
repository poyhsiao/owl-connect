package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const orimonTestCredentials = `{"apiKey":"secret"}`

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func newOrimonTestExecutor(t *testing.T, handler http.HandlerFunc) *OrimonExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &OrimonExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestOrimonSendMessage(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newOrimonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/conversation/api/message" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "apiKey secret" {
			t.Errorf("Authorization = %q, want %q", got, "apiKey secret")
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"status":"ok","message":"sent","data":{"sessionId":"s1","messages":[{"id":"m1","payload":{"text":"hi"}}]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "orimon.send_message",
		Credentials: orimonTestCredentials,
		Input:       map[string]any{"tenantId": "tenant-1", "message": "hello"},
	})
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}

	info := request["info"].(map[string]any)
	if info["tenantId"] != "tenant-1" || info["sender"] != "user" || info["platformName"] != "web" {
		t.Errorf("info = %#v", info)
	}
	suffix := "_tenant-1"
	psid := info["psid"].(string)
	if len(psid) <= len(suffix) || psid[len(psid)-len(suffix):] != suffix || !uuidPattern.MatchString(psid[:len(psid)-len(suffix)]) {
		t.Errorf("psid = %q, want a UUID suffixed with the tenant id", psid)
	}
	message := request["message"].(map[string]any)
	if message["type"] != "text" || !uuidPattern.MatchString(message["id"].(string)) {
		t.Errorf("message = %#v", message)
	}
	if payload := message["payload"].(map[string]any); payload["text"] != "hello" {
		t.Errorf("payload = %#v", payload)
	}
	if out.(map[string]any)["status"] != "ok" {
		t.Errorf("output = %#v", out)
	}
}

func TestOrimonSendMessageKeepsProvidedIdentifiers(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newOrimonTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "orimon.send_message",
		Credentials: orimonTestCredentials,
		Input:       map[string]any{"tenantId": "tenant-1", "message": "hello", "psid": "  session-1  ", "messageId": " message-1 "},
	})
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}
	info := request["info"].(map[string]any)
	message := request["message"].(map[string]any)
	if info["psid"] != "session-1" || message["id"] != "message-1" {
		t.Errorf("psid = %#v, id = %#v", info["psid"], message["id"])
	}
}

func TestOrimonErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"message":"bad body"}`, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"non-object success", http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newOrimonTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "orimon.send_message",
				Credentials: orimonTestCredentials,
				Input:       map[string]any{"tenantId": "tenant-1", "message": "hello"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestOrimonInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newOrimonTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, input := range []map[string]any{
		{"tenantId": "tenant-1"},
		{"tenantId": "tenant-1", "message": "   "},
		{"message": "hello"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "orimon.send_message",
			Credentials: orimonTestCredentials,
			Input:       input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "orimon.send_message",
			Credentials: credentials,
			Input:       map[string]any{"tenantId": "tenant-1", "message": "hello"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestOrimonUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newOrimonTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "orimon.other", Credentials: orimonTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
