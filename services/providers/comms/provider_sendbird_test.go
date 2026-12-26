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

const sendbirdTestCredentials = `{"apiKey":"sendbird-secret","applicationId":"app-123"}`

func newSendbirdTestExecutor(t *testing.T, handler http.HandlerFunc) *sendbirdExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSendbirdExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v3"
	return executor
}

func TestSendbirdActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sendbird.list_users", http.MethodGet, "/v3/users?limit=10", map[string]any{"limit": 10}, `{"users":[]}`},
		{"sendbird.view_user", http.MethodGet, "/v3/users/U1", map[string]any{"user_id": "U1"}, `{"user_id":"U1"}`},
		{"sendbird.create_user", http.MethodPost, "/v3/users", map[string]any{"user_id": "U1"}, `{"user_id":"U1"}`},
		{"sendbird.update_user", http.MethodPut, "/v3/users/U1", map[string]any{"user_id": "U1", "nickname": "Ada"}, `{"nickname":"Ada"}`},
		{"sendbird.delete_user", http.MethodDelete, "/v3/users/U1", map[string]any{"user_id": "U1"}, ``},
		{"sendbird.issue_session_token", http.MethodPost, "/v3/users/U1/token", map[string]any{"user_id": "U1"}, `{"session_token":"tok"}`},
		{"sendbird.revoke_all_session_tokens", http.MethodDelete, "/v3/users/U1/token", map[string]any{"user_id": "U1"}, ``},
		{"sendbird.get_number_of_unread_items", http.MethodGet, "/v3/users/U1/unread_item_count?item_keys=a%2Cb", map[string]any{"user_id": "U1", "item_keys": []any{"a", "b"}}, `{"unread_item_count":2}`},
		{"sendbird.mark_all_user_messages_as_read", http.MethodPut, "/v3/users/U1/mark_as_read_all", map[string]any{"user_id": "U1"}, ``},
		{"sendbird.leave_group_channels", http.MethodPut, "/v3/users/U1/my_group_channels/leave", map[string]any{"user_id": "U1"}, ``},
		{"sendbird.list_group_channels", http.MethodGet, "/v3/group_channels", nil, `{"channels":[]}`},
		{"sendbird.view_group_channel", http.MethodGet, "/v3/group_channels/C1", map[string]any{"channel_url": "C1"}, `{"channel_url":"C1"}`},
		{"sendbird.create_channel", http.MethodPost, "/v3/group_channels", map[string]any{"name": "room"}, `{"channel_url":"C1"}`},
		{"sendbird.update_group_channel", http.MethodPut, "/v3/group_channels/C1", map[string]any{"channel_url": "C1", "name": "room2"}, `{"channel_url":"C1"}`},
		{"sendbird.delete_channel", http.MethodDelete, "/v3/group_channels/C1", map[string]any{"channel_url": "C1"}, ``},
		{"sendbird.list_members_group_channel", http.MethodGet, "/v3/group_channels/C1/members", map[string]any{"channel_url": "C1"}, `{"members":[]}`},
		{"sendbird.add_members_group_channel", http.MethodPost, "/v3/group_channels/C1/invite", map[string]any{"channel_url": "C1", "user_ids": []any{"U1"}}, `{"invited_users":[]}`},
		{"sendbird.list_group_channel_messages", http.MethodGet, "/v3/group_channels/C1/messages", map[string]any{"channel_url": "C1"}, `{"messages":[]}`},
		{"sendbird.view_message", http.MethodGet, "/v3/group_channels/C1/messages/100", map[string]any{"channel_url": "C1", "message_id": 100}, `{"message_id":100}`},
		{"sendbird.send_message", http.MethodPost, "/v3/group_channels/C1/messages", map[string]any{"channel_url": "C1", "message": "hi"}, `{"message":"hi"}`},
		{"sendbird.update_message", http.MethodPut, "/v3/group_channels/C1/messages/100", map[string]any{"channel_url": "C1", "message_id": 100, "message": "bye"}, `{"message":"bye"}`},
		{"sendbird.delete_message", http.MethodDelete, "/v3/group_channels/C1/messages/100", map[string]any{"channel_url": "C1", "message_id": 100}, ``},
		{"sendbird.list_banned_members", http.MethodGet, "/v3/group_channels/C1/ban", map[string]any{"channel_url": "C1"}, `{"banned":[]}`},
		{"sendbird.ban_user_from_group_channel", http.MethodPost, "/v3/group_channels/C1/ban", map[string]any{"channel_url": "C1", "user_id": "U1"}, ``},
		{"sendbird.unban_user", http.MethodDelete, "/v3/group_channels/C1/ban/U1", map[string]any{"channel_url": "C1", "banned_user_id": "U1"}, ``},
		{"sendbird.mute_user", http.MethodPost, "/v3/group_channels/C1/mute", map[string]any{"channel_url": "C1", "user_id": "U1"}, ``},
		{"sendbird.unmute_user", http.MethodDelete, "/v3/group_channels/C1/mute/U1", map[string]any{"channel_url": "C1", "muted_user_id": "U1"}, ``},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSendbirdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("Api-Token"); got != "sendbird-secret" {
					t.Errorf("Api-Token = %q", got)
				}
				if r.ContentLength > 0 {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sendbirdTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSendbirdChannelCountsAndErrors(t *testing.T) {
	t.Parallel()

	counts := newSendbirdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("state"); got != "joined_only" {
			t.Errorf("state = %q", got)
		}
		_, _ = w.Write([]byte(`{"group_channel_count":4}`))
	})
	out, err := counts.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sendbird.get_number_of_channels_by_join_status", Credentials: sendbirdTestCredentials,
		Input: map[string]any{"user_id": "U1", "state": "joined_only"},
	})
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if out.(map[string]any)["joined"] != 4 || out.(map[string]any)["total"] != 4 {
		t.Fatalf("counts output = %#v", out)
	}

	executor := newSendbirdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sendbird-secret rejected"}`))
	})

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendbird.list_users", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendbird.list_users", Credentials: `{"apiKey":"k","applicationId":"bad/id"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendbird.view_user", Credentials: sendbirdTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendbird.list_users", Credentials: sendbirdTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sendbird-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendbird.unknown", Credentials: sendbirdTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSendbirdTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendbird.list_users", Credentials: sendbirdTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
