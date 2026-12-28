package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const timelinesaiTestCredentials = `{"apiKey":"timelinesai-secret"}`

func newTimelinesAITestExecutor(t *testing.T, handler http.HandlerFunc) *timelinesaiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTimelinesAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTimelinesAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		wantArray  bool
	}{
		{action: "timelinesai.get_workspace", wantPath: "/workspace"},
		{action: "timelinesai.list_whatsapp_accounts", wantPath: "/whatsapp_accounts"},
		{action: "timelinesai.list_chats", input: map[string]any{"page": float64(2), "closed": false}, wantPath: "/chats", wantQuery: map[string]string{"page": "2", "closed": "false"}},
		{action: "timelinesai.get_chat", input: map[string]any{"chatId": "c1"}, wantPath: "/chats/c1"},
		{action: "timelinesai.list_chat_messages", input: map[string]any{"chatId": "c1", "fromMe": true}, wantPath: "/chats/c1/messages", wantQuery: map[string]string{"from_me": "true"}},
		{action: "timelinesai.get_message", input: map[string]any{"messageUid": "m1"}, wantPath: "/messages/m1"},
		{action: "timelinesai.get_message_status", input: map[string]any{"messageUid": "m1"}, wantPath: "/messages/m1/status_history", wantArray: true},
		{action: "timelinesai.send_message_to_chat", input: map[string]any{"chatId": "c1", "text": "hi", "replyTo": "m1"}, wantMethod: http.MethodPost, wantPath: "/chats/c1/messages", wantBody: map[string]any{"text": "hi", "reply_to": "m1"}},
		{action: "timelinesai.send_message_to_phone", input: map[string]any{"phone": "+15551234567", "text": "hi"}, wantMethod: http.MethodPost, wantPath: "/messages", wantBody: map[string]any{"phone": "+15551234567", "text": "hi"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTimelinesAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer timelinesai-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				if tc.wantArray {
					_, _ = w.Write([]byte(`[{"status":"sent"}]`))
					return
				}
				_, _ = w.Write([]byte(`{"message_uid":"m1","chats":[],"messages":[],"whatsapp_accounts":[],"has_more_pages":false}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: timelinesaiTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTimelinesAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTimelinesAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"timelinesai-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelinesai.get_workspace", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelinesai.get_chat", Credentials: timelinesaiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelinesai.send_message_to_chat", Credentials: timelinesaiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelinesai.get_workspace", Credentials: timelinesaiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "timelinesai-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timelinesai.unknown", Credentials: timelinesaiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
