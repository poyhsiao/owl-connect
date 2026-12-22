package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const whatsableTestCredentials = `{"apiKey":"secret"}`

func newWhatsableTestExecutor(t *testing.T, handler http.HandlerFunc) *WhatsableExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &WhatsableExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestWhatsableSendMessage(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newWhatsableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/send" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "secret" {
			t.Errorf("Authorization = %q, want %q", got, "secret")
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"success":true,"message":"accepted","details":{"messages":[{"id":"m1","message_status":"accepted"}]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "whatsable.send_message",
		Credentials: whatsableTestCredentials,
		Input: map[string]any{
			"to":         "+14155551234",
			"text":       "hello",
			"attachment": "https://example.test/file.pdf",
			"filename":   "file.pdf",
		},
	})
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}

	for key, want := range map[string]any{
		"to":         "+14155551234",
		"text":       "hello",
		"attachment": "https://example.test/file.pdf",
		"filename":   "file.pdf",
	} {
		if request[key] != want {
			t.Errorf("request %s = %#v, want %#v", key, request[key], want)
		}
	}
	if record := out.(map[string]any); record["success"] != true || record["message"] != "accepted" {
		t.Errorf("output = %#v", record)
	}
}

func TestWhatsableSendMessageOmitsOptionalFields(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newWhatsableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"success":true}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "whatsable.send_message",
		Credentials: whatsableTestCredentials,
		Input:       map[string]any{"to": "+14155551234", "text": "hello"},
	})
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}
	for _, key := range []string{"attachment", "filename"} {
		if _, ok := request[key]; ok {
			t.Errorf("request contains %s = %#v, want it omitted", key, request[key])
		}
	}
}

func TestWhatsableErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"message":"bad number"}`, "provider_error", http.StatusBadGateway},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway},
		{"plain text error", http.StatusInternalServerError, `upstream exploded`, "provider_error", http.StatusBadGateway},
		{"invalid success json", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{"non-object success", http.StatusOK, `[]`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newWhatsableTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "whatsable.send_message",
				Credentials: whatsableTestCredentials,
				Input:       map[string]any{"to": "+14155551234", "text": "hello"},
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestWhatsableInputAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newWhatsableTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("invalid requests must not reach the upstream")
	})

	for _, input := range []map[string]any{
		{"text": "hello"},
		{"to": "+14155551234"},
		{"to": "+14155551234", "text": "   "},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "whatsable.send_message",
			Credentials: whatsableTestCredentials,
			Input:       input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "whatsable.send_message",
			Credentials: credentials,
			Input:       map[string]any{"to": "+14155551234", "text": "hello"},
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestWhatsableUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newWhatsableTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "whatsable.other", Credentials: whatsableTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
