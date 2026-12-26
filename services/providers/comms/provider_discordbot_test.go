package comms

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const discordbotTestCredentials = `{"apiKey":"discord-secret"}`

func newDiscordbotTestExecutor(t *testing.T, handler http.HandlerFunc) *discordbotExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &discordbotExecutor{client: server.Client(), baseURL: server.URL + "/api/v10"}
}

func TestDiscordbotCoreActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action    string
		method    string
		path      string
		input     map[string]any
		wantQuery string
		wantBody  string
		response  string
		wantKey   string
	}{
		{"discordbot.get_my_application", http.MethodGet, "/applications/@me", map[string]any{}, "", "", `{"id":"1"}`, "id"},
		{"discordbot.get_application", http.MethodGet, "/applications/123", map[string]any{"application_id": "123"}, "", "", `{"id":"123"}`, "id"},
		{"discordbot.get_gateway", http.MethodGet, "/gateway", map[string]any{}, "", "", `{"url":"wss://gateway"}`, "url"},
		{"discordbot.get_bot_gateway", http.MethodGet, "/gateway/bot", map[string]any{}, "", "", `{"shards":1}`, "shards"},
		{"discordbot.get_user", http.MethodGet, "/users/123", map[string]any{"user_id": "123"}, "", "", `{"id":"123"}`, "id"},
		{"discordbot.get_channel", http.MethodGet, "/channels/123", map[string]any{"channel_id": "123"}, "", "", `{"id":"123"}`, "id"},
		{"discordbot.list_messages", http.MethodGet, "/channels/123/messages", map[string]any{"channel_id": "123", "limit": 5}, "limit=5", "", `[{"id":"m1"}]`, "messages"},
		{"discordbot.create_message", http.MethodPost, "/channels/123/messages", map[string]any{"channel_id": "123", "content": "hi"}, "", `"content":"hi"`, `{"id":"m1"}`, "message"},
		{"discordbot.delete_message", http.MethodDelete, "/channels/123/messages/456", map[string]any{"channel_id": "123", "message_id": "456"}, "", "", "", "success"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDiscordbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath := strings.TrimPrefix(r.URL.Path, "/api/v10")
				if r.Method != test.method || gotPath != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, gotPath, test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				if test.action == "discordbot.delete_message" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: discordbotTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDiscordbotGuildActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action    string
		method    string
		path      string
		input     map[string]any
		wantQuery string
		wantBody  string
		response  string
		wantKey   string
	}{
		{"discordbot.get_guild", http.MethodGet, "/guilds/100", map[string]any{"guild_id": "100", "with_counts": true}, "with_counts=true", "", `{"id":"100"}`, "id"},
		{"discordbot.list_guild_channels", http.MethodGet, "/guilds/100/channels", map[string]any{"guild_id": "100"}, "", "", `[{"id":"1"}]`, "channels"},
		{"discordbot.create_guild_channel", http.MethodPost, "/guilds/100/channels", map[string]any{"guild_id": "100", "name": "general"}, "", `"name":"general"`, `{"id":"2"}`, "channel"},
		{"discordbot.get_guild_member", http.MethodGet, "/guilds/100/members/200", map[string]any{"guild_id": "100", "user_id": "200"}, "", "", `{"user":{"id":"200"}}`, "user"},
		{"discordbot.add_guild_member_role", http.MethodPut, "/guilds/100/members/200/roles/300", map[string]any{"guild_id": "100", "user_id": "200", "role_id": "300", "audit_log_reason": "promotion"}, "", "", "", "success"},
		{"discordbot.list_guild_bans", http.MethodGet, "/guilds/100/bans", map[string]any{"guild_id": "100", "limit": 10}, "limit=10", "", `[{"reason":"x"}]`, "bans"},
		{"discordbot.create_guild_ban", http.MethodPut, "/guilds/100/bans/200", map[string]any{"guild_id": "100", "user_id": "200", "delete_message_seconds": 60}, "", `"delete_message_seconds":60`, "", "success"},
		{"discordbot.bulk_guild_ban", http.MethodPost, "/guilds/100/bulk-ban", map[string]any{"guild_id": "100", "user_ids": []any{"200"}}, "", `"user_ids":["200"]`, `{"banned_users":["200"],"failed_users":[]}`, "banned_users"},
		{"discordbot.list_guild_roles", http.MethodGet, "/guilds/100/roles", map[string]any{"guild_id": "100"}, "", "", `[{"id":"300"}]`, "roles"},
		{"discordbot.delete_guild_role", http.MethodDelete, "/guilds/100/roles/300", map[string]any{"guild_id": "100", "role_id": "300"}, "", "", "", "success"},
		{"discordbot.get_guild_widget_png", http.MethodGet, "/guilds/100/widget.png", map[string]any{"guild_id": "100", "style": "shield"}, "style=shield", "", "PNG", "dataBase64"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDiscordbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath := strings.TrimPrefix(r.URL.Path, "/api/v10")
				if r.Method != test.method || gotPath != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, gotPath, test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				if test.action == "discordbot.add_guild_member_role" {
					if got := r.Header.Get("X-Audit-Log-Reason"); got != "promotion" {
						t.Errorf("X-Audit-Log-Reason = %q", got)
					}
				}
				if test.action == "discordbot.get_guild_widget_png" {
					if r.Header.Get("Authorization") != "" {
						t.Error("widget.png should be unauthenticated")
					}
					w.Header().Set("content-type", "image/png")
					_, _ = io.WriteString(w, "PNG")
					return
				}
				if got := r.Header.Get("Authorization"); got != "Bot discord-secret" {
					t.Errorf("Authorization = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				if test.wantKey == "success" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: discordbotTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			record := out.(map[string]any)
			if _, ok := record[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
			if test.action == "discordbot.get_guild_widget_png" && record["dataBase64"] != base64.StdEncoding.EncodeToString([]byte("PNG")) {
				t.Errorf("dataBase64 = %#v", record["dataBase64"])
			}
		})
	}
}

func TestDiscordbotAllActionsRouted(t *testing.T) {
	t.Parallel()

	executor := newDiscordbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	base := map[string]any{
		"guild_id": "100", "user_id": "200", "channel_id": "300", "message_id": "400",
		"role_id": "500", "integration_id": "600", "application_id": "700",
		"name": "general", "content": "hi", "query": "alice", "access_token": "oauth-token",
		"user_ids": []any{"200"}, "positions": []any{map[string]any{"id": "300", "position": 1}},
	}
	actions := []string{
		"add_guild_member", "add_guild_member_role", "begin_guild_prune", "bulk_guild_ban",
		"create_guild_ban", "create_guild_channel", "create_guild_role", "create_message",
		"delete_guild_integration", "delete_guild_role", "delete_message", "get_application",
		"get_bot_gateway", "get_channel", "get_gateway", "get_guild", "get_guild_ban",
		"get_guild_member", "get_guild_onboarding", "get_guild_preview", "get_guild_prune_count",
		"get_guild_role", "get_guild_role_member_counts", "get_guild_vanity_url",
		"get_guild_welcome_screen", "get_guild_widget", "get_guild_widget_png",
		"get_guild_widget_settings", "get_my_application", "get_public_keys", "get_user",
		"list_active_guild_threads", "list_guild_bans", "list_guild_channels",
		"list_guild_integrations", "list_guild_invites", "list_guild_members",
		"list_guild_roles", "list_guild_voice_regions", "list_messages", "modify_current_member",
		"modify_guild", "modify_guild_channel_positions", "modify_guild_incident_actions",
		"modify_guild_member", "modify_guild_onboarding", "modify_guild_role",
		"modify_guild_role_positions", "modify_guild_welcome_screen", "modify_guild_widget",
		"remove_guild_ban", "remove_guild_member", "remove_guild_member_role",
		"search_guild_members", "test_auth",
	}
	for _, action := range actions {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "discordbot." + action, Credentials: discordbotTestCredentials, Input: base,
		})
		if err != nil {
			t.Errorf("action %s: %v", action, err)
		}
	}
}

func TestDiscordbotValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDiscordbotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"missing permissions for discord-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "discordbot.get_guild", Credentials: discordbotTestCredentials, Input: map[string]any{"guild_id": "100"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "discord-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"discordbot.get_guild", map[string]any{"guild_id": "../roles/1"}},
		{"discordbot.create_message", map[string]any{"channel_id": "123"}},
		{"discordbot.list_messages", map[string]any{"channel_id": "123", "before": "1", "after": "2"}},
		{"discordbot.bulk_guild_ban", map[string]any{"guild_id": "100", "user_ids": []any{}}},
		{"discordbot.modify_guild_channel_positions", map[string]any{"guild_id": "100", "positions": []any{}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: discordbotTestCredentials, Input: test.input,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "discordbot.test_auth", Credentials: "",
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
