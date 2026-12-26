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

const superchatTestCredentials = `{"apiKey":"chat-secret"}`

func newSuperchatTestExecutor(t *testing.T, handler http.HandlerFunc) *superchatExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSuperchatExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSuperchatActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
		wantKey    string
		paginated  bool
	}{
		{action: "superchat.get_me", wantMethod: http.MethodGet, wantPath: "/me", wantKey: "profile"},
		{action: "superchat.list_channels", input: map[string]any{"limit": 5}, wantMethod: http.MethodGet, wantPath: "/channels", wantQuery: "limit=5", wantKey: "channels", paginated: true},
		{action: "superchat.get_channel", input: map[string]any{"channel_id": "ch1"}, wantMethod: http.MethodGet, wantPath: "/channels/ch1", wantKey: "channel"},
		{action: "superchat.list_contacts", wantMethod: http.MethodGet, wantPath: "/contacts", wantKey: "contacts", paginated: true},
		{action: "superchat.create_contact", input: map[string]any{"first_name": "Ada"}, wantMethod: http.MethodPost, wantPath: "/contacts", wantBody: map[string]any{"first_name": "Ada"}, wantKey: "contact"},
		{action: "superchat.get_contact", input: map[string]any{"contact_id": "co1"}, wantMethod: http.MethodGet, wantPath: "/contacts/co1", wantKey: "contact"},
		{action: "superchat.update_contact", input: map[string]any{"contact_id": "co1", "last_name": "Lovelace"}, wantMethod: http.MethodPatch, wantPath: "/contacts/co1", wantBody: map[string]any{"last_name": "Lovelace"}, wantKey: "contact"},
		{action: "superchat.search_contacts", input: map[string]any{"field": "email", "value": "ada@example.com"}, wantMethod: http.MethodPost, wantPath: "/contacts/search", wantKey: "contacts", paginated: true},
		{action: "superchat.send_text_message", input: map[string]any{"identifier": "ada@example.com", "channel_id": "ch1", "body": "Hi"}, wantMethod: http.MethodPost, wantPath: "/messages", wantKey: "message"},
		{action: "superchat.send_email_message", input: map[string]any{"identifier": "ada@example.com", "channel_id": "ch1", "text": "Hello"}, wantMethod: http.MethodPost, wantPath: "/messages", wantKey: "message"},
		{action: "superchat.send_whatsapp_template_message", input: map[string]any{"identifier": "+123", "channel_id": "ch1", "template_id": "tpl1"}, wantMethod: http.MethodPost, wantPath: "/messages", wantKey: "message"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSuperchatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "chat-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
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
				if tc.paginated {
					_, _ = w.Write([]byte(`{"results":[{"id":1}],"pagination":{"next":null}}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":1}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: superchatTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %s", out, tc.wantKey)
			}
			if tc.paginated {
				if record["pagination"] == nil {
					t.Fatalf("output missing pagination: %v", record)
				}
			}
		})
	}
}

func TestSuperchatValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSuperchatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"chat-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "superchat.get_me", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "superchat.get_contact", Credentials: superchatTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "superchat.send_text_message", Credentials: superchatTestCredentials, Input: map[string]any{"channel_id": "ch1", "body": "Hi"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "superchat.get_me", Credentials: superchatTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "chat-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "superchat.unknown", Credentials: superchatTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSuperchatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "superchat.get_me", Credentials: superchatTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
