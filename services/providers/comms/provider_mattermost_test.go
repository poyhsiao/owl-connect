package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mattermostTestCredentials = `{"apiKey":"mm-secret","instanceUrl":"https://chat.example.com"}`

func TestMattermostExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMattermostExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	status, body = http.StatusOK, `{"id":"u1","username":"alice"}`
	out, err := execute("mattermost.get_current_user", mattermostTestCredentials, nil)
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/users/me" || lastRequest.Header.Get("Authorization") != "Bearer mm-secret" {
		t.Fatalf("get_current_user request = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastRequest.Header.Get("Authorization"))
	}
	result, _ := out.(map[string]any)
	user, _ := result["user"].(map[string]any)
	if user["username"] != "alice" {
		t.Fatalf("get_current_user = %#v", result)
	}

	status, body = http.StatusOK, `[{"id":"t1"}]`
	if _, err := execute("mattermost.list_user_teams", mattermostTestCredentials, nil); err != nil {
		t.Fatalf("list_user_teams: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/users/me/teams" {
		t.Fatalf("list_user_teams path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"id":"t1","name":"team"}`
	if _, err := execute("mattermost.get_team", mattermostTestCredentials, map[string]any{"teamId": "t1"}); err != nil {
		t.Fatalf("get_team: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/teams/t1" {
		t.Fatalf("get_team path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `[{"id":"c1"}]`
	if _, err := execute("mattermost.list_team_channels", mattermostTestCredentials, map[string]any{"teamId": "t1", "page": 1, "perPage": 20}); err != nil {
		t.Fatalf("list_team_channels: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/teams/t1/channels" || lastRequest.URL.Query().Get("per_page") != "20" {
		t.Fatalf("list_team_channels = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}

	status, body = http.StatusOK, `{"id":"c1","display_name":"general"}`
	if _, err := execute("mattermost.get_channel", mattermostTestCredentials, map[string]any{"channelId": "c1"}); err != nil {
		t.Fatalf("get_channel: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/channels/c1" {
		t.Fatalf("get_channel path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"order":["p1","p2"],"posts":{"p1":{"id":"p1","message":"hi"},"p2":{"id":"p2","message":"yo"}}}`
	out, err = execute("mattermost.list_channel_posts", mattermostTestCredentials, map[string]any{"channelId": "c1", "since": 100})
	if err != nil {
		t.Fatalf("list_channel_posts: %v", err)
	}
	result, _ = out.(map[string]any)
	posts, _ := result["posts"].([]any)
	if len(posts) != 2 || lastRequest.URL.Query().Get("since") != "100" {
		t.Fatalf("list_channel_posts = %#v query %s", result, lastRequest.URL.RawQuery)
	}

	status, body = http.StatusCreated, `{"id":"p3","message":"hello"}`
	if _, err := execute("mattermost.create_post", mattermostTestCredentials, map[string]any{"channelId": "c1", "message": "hello"}); err != nil {
		t.Fatalf("create_post: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/api/v4/posts" || !strings.Contains(lastBody, `"channel_id":"c1"`) {
		t.Fatalf("create_post = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastBody)
	}

	status, body = http.StatusUnauthorized, `{"message":"bad token mm-secret"}`
	_, err = execute("mattermost.get_current_user", mattermostTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"rate limited"}`
	_, err = execute("mattermost.get_current_user", mattermostTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("mattermost.get_current_user", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("mattermost.get_current_user", `{"apiKey":"k","instanceUrl":"http://chat.example.com"}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("mattermost.create_post", mattermostTestCredentials, map[string]any{"channelId": "c1"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mattermost.list_channel_posts", mattermostTestCredentials, map[string]any{"channelId": "c1", "since": 1, "page": 1})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mattermost.get_team", mattermostTestCredentials, map[string]any{"teamId": "a/b"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
