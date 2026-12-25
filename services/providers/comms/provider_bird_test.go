package comms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const birdTestCredentials = `{"apiKey":"bird_key"}`

type birdTestServer struct {
	executor *birdExecutor
	method   string
	path     string
	query    string
	body     string
	status   int
	response string
}

func newBirdTestServer(t *testing.T) *birdTestServer {
	t.Helper()

	state := &birdTestServer{status: http.StatusOK, response: `{}`}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		state.method, state.path, state.query = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		state.body = string(raw)
		w.WriteHeader(state.status)
		_, _ = io.WriteString(w, state.response)
	})
	state.executor = &birdExecutor{client: server.Client(), baseURL: server.URL}

	return state
}

func birdExecute(t *testing.T, executor *birdExecutor, action string, input map[string]any) (any, error) {
	t.Helper()

	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: birdTestCredentials,
	})
}

func TestBirdListChannels(t *testing.T) {
	t.Parallel()
	server := newBirdTestServer(t)
	server.response = `{"results":[{"id":"c1"},{"id":"c2"}],"nextPageToken":"next"}`

	out, err := birdExecute(t, server.executor, "bird.list_channels", map[string]any{
		"workspaceId":      "ws 1",
		"limit":            float64(5),
		"reverse":          true,
		"platformStatus":   "GA",
		"channelIds":       []any{"c1", "c2"},
		"resourceOwnerIds": []any{"r1"},
		"useCaseType":      "otp",
	})
	if err != nil {
		t.Fatalf("list_channels: %v", err)
	}
	if server.method != http.MethodGet || server.path != "/workspaces/ws%201/channels" {
		t.Fatalf("request = %s %s", server.method, server.path)
	}
	wantQuery := url.Values{
		"limit":           {"5"},
		"reverse":         {"true"},
		"status":          {"GA"},
		"channelIds":      {"c1,c2"},
		"resourceOwnerId": {"r1"},
		"useCaseType":     {"otp"},
	}.Encode()
	if server.query != wantQuery {
		t.Fatalf("query = %q, want %q", server.query, wantQuery)
	}
	payload := out.(map[string]any)
	if len(payload["channels"].([]any)) != 2 || payload["nextPageToken"] != "next" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestBirdMessageActions(t *testing.T) {
	t.Parallel()
	server := newBirdTestServer(t)

	server.response = `{"id":"m1","status":"sent"}`
	out, err := birdExecute(t, server.executor, "bird.send_message", map[string]any{
		"workspaceId": "ws",
		"channelId":   "ch",
		"message":     map[string]any{"body": map[string]any{"text": "hi"}},
	})
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}
	if server.method != http.MethodPost || server.path != "/workspaces/ws/channels/ch/messages" {
		t.Fatalf("send request = %s %s", server.method, server.path)
	}
	if server.body != `{"body":{"text":"hi"}}` {
		t.Fatalf("send body = %s", server.body)
	}
	payload := out.(map[string]any)
	if payload["messageId"] != "m1" || payload["message"].(map[string]any)["status"] != "sent" {
		t.Fatalf("send payload = %#v", payload)
	}

	server.response = `{"id":"batch1","messages":[{"id":"m1"},{"id":"m2"},{"missing":"id"}]}`
	out, err = birdExecute(t, server.executor, "bird.send_batch_messages", map[string]any{
		"workspaceId": "ws",
		"channelId":   "ch",
		"messages": []any{
			map[string]any{"template": map[string]any{"name": "welcome"}},
			map[string]any{"body": map[string]any{"text": "two"}},
		},
	})
	if err != nil {
		t.Fatalf("send_batch_messages: %v", err)
	}
	if server.path != "/workspaces/ws/channels/ch/batch/messages" {
		t.Fatalf("batch path = %s", server.path)
	}
	var batchBody map[string]any
	if err := json.Unmarshal([]byte(server.body), &batchBody); err != nil {
		t.Fatalf("batch body: %v", err)
	}
	if len(batchBody["messageRequests"].([]any)) != 2 {
		t.Fatalf("batch body = %#v", batchBody)
	}
	payload = out.(map[string]any)
	if payload["batchId"] != "batch1" || len(payload["messageIds"].([]any)) != 2 {
		t.Fatalf("batch payload = %#v", payload)
	}

	server.response = `{"results":[{"type":"click"}]}`
	out, err = birdExecute(t, server.executor, "bird.list_message_interactions", map[string]any{
		"workspaceId": "ws", "channelId": "ch", "messageId": "m1",
	})
	if err != nil {
		t.Fatalf("list_message_interactions: %v", err)
	}
	if server.path != "/workspaces/ws/channels/ch/messages/m1/interactions" {
		t.Fatalf("interactions path = %s", server.path)
	}
	if len(out.(map[string]any)["interactions"].([]any)) != 1 {
		t.Fatalf("interactions payload = %#v", out)
	}

	server.response = `{"id":"m1"}`
	if _, err := birdExecute(t, server.executor, "bird.get_message", map[string]any{
		"workspaceId": "ws", "channelId": "ch", "messageId": "m1",
	}); err != nil {
		t.Fatalf("get_message: %v", err)
	}
}

func TestBirdContactActions(t *testing.T) {
	t.Parallel()
	server := newBirdTestServer(t)

	server.response = `{"id":"c1","displayName":"Ada"}`
	out, err := birdExecute(t, server.executor, "bird.get_contact", map[string]any{
		"workspaceId": "ws", "contactId": "c1", "attribute": "email",
	})
	if err != nil {
		t.Fatalf("get_contact: %v", err)
	}
	if server.method != http.MethodGet || server.path != "/workspaces/ws/contacts/c1" || server.query != "attribute=email" {
		t.Fatalf("get contact request = %s %s?%s", server.method, server.path, server.query)
	}
	if out.(map[string]any)["contact"].(map[string]any)["id"] != "c1" {
		t.Fatalf("get contact payload = %#v", out)
	}

	server.response = `{"results":[{"id":"c2"}]}`
	if _, err := birdExecute(t, server.executor, "bird.search_contact_by_identifier", map[string]any{
		"workspaceId": "ws", "identifier": map[string]any{"key": "emailaddress", "value": "a@example.com"},
	}); err != nil {
		t.Fatalf("search_contact_by_identifier: %v", err)
	}
	if server.method != http.MethodPost || server.path != "/workspaces/ws/contacts/search" {
		t.Fatalf("search request = %s %s", server.method, server.path)
	}

	server.response = `{"id":"c3"}`
	if _, err := birdExecute(t, server.executor, "bird.create_contact", map[string]any{
		"workspaceId": "ws", "contact": map[string]any{"displayName": "Ada"},
	}); err != nil {
		t.Fatalf("create_contact: %v", err)
	}
	if server.method != http.MethodPost || server.path != "/workspaces/ws/contacts" {
		t.Fatalf("create request = %s %s", server.method, server.path)
	}

	server.response = `{"id":"c3"}`
	if _, err := birdExecute(t, server.executor, "bird.update_contact", map[string]any{
		"workspaceId": "ws", "contactId": "c3", "patch": map[string]any{"attributes": map[string]any{"tier": "gold"}},
	}); err != nil {
		t.Fatalf("update_contact: %v", err)
	}
	if server.method != http.MethodPatch || server.path != "/workspaces/ws/contacts/c3" {
		t.Fatalf("update request = %s %s", server.method, server.path)
	}

	server.response = ``
	out, err = birdExecute(t, server.executor, "bird.delete_contact", map[string]any{"workspaceId": "ws", "contactId": "c3"})
	if err != nil {
		t.Fatalf("delete_contact: %v", err)
	}
	payload := out.(map[string]any)
	if server.method != http.MethodDelete || payload["contactId"] != "c3" || payload["deleted"] != true {
		t.Fatalf("delete = %s %#v", server.method, payload)
	}
}

func TestBirdInvalidInput(t *testing.T) {
	t.Parallel()
	server := newBirdTestServer(t)

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing workspace", "bird.list_channels", map[string]any{}},
		{"missing channel", "bird.get_channel", map[string]any{"workspaceId": "ws"}},
		{"message not object", "bird.send_message", map[string]any{"workspaceId": "ws", "channelId": "ch", "message": "hi"}},
		{"message without content", "bird.send_message", map[string]any{"workspaceId": "ws", "channelId": "ch", "message": map[string]any{}}},
		{"messages not array", "bird.send_batch_messages", map[string]any{"workspaceId": "ws", "channelId": "ch", "messages": "hi"}},
		{"empty contact", "bird.create_contact", map[string]any{"workspaceId": "ws", "contact": map[string]any{}}},
		{"empty patch", "bird.update_contact", map[string]any{"workspaceId": "ws", "contactId": "c1", "patch": map[string]any{}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := birdExecute(t, server.executor, test.action, test.input)
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBirdErrors(t *testing.T) {
	t.Parallel()
	server := newBirdTestServer(t)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := server.executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "bird.list_contacts", Input: map[string]any{"workspaceId": "ws"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := server.executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bird.unknown", Credentials: birdTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)

	for _, test := range []struct {
		status int
		code   string
		want   int
	}{
		{http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{http.StatusNotFound, "provider_error", http.StatusNotFound},
		{http.StatusBadRequest, "provider_error", http.StatusBadRequest},
		{http.StatusTooManyRequests, "provider_error", http.StatusBadGateway},
		{http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		server.status, server.response = test.status, `{"message":"upstream said no"}`
		_, err := birdExecute(t, server.executor, "bird.list_contacts", map[string]any{"workspaceId": "ws"})
		providertest.RequireRuntimeStatus(t, err, test.code, test.want)
	}
}

func TestBirdIdentity(t *testing.T) {
	t.Parallel()
	server := newBirdTestServer(t)
	server.response = `{"results":[{"id":"ws1","name":"Acme"}]}`

	identity, err := server.executor.QueryIdentity(context.Background(), birdTestCredentials)
	if err != nil || identity != "bird:ws1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	if server.path != "/workspaces" || server.query != "limit=1" {
		t.Fatalf("identity request = %s?%s", server.path, server.query)
	}

	server.status, server.response = http.StatusUnauthorized, `{"message":"bad key"}`
	_, err = server.executor.QueryIdentity(context.Background(), birdTestCredentials)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
