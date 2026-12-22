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

func TestPushinatorExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var paths []string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		paths = append(paths, r.URL.Path)
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v2/channels":
			_, _ = io.WriteString(w, `{"id":"channel-1","name":"alerts"}`)
		case "/api/v2/notifications/send":
			_, _ = io.WriteString(w, `{"success":true,"message":"sent"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"success":false,"message":"missing"}`)
		}
	})

	executor := NewPushinatorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v2"

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "pushinator.create_channel",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"name": "alerts"},
	})
	if err != nil {
		t.Fatalf("create_channel: %v", err)
	}
	if authorization != "Bearer secret" || body["name"] != "alerts" {
		t.Fatalf("authorization = %q, body = %#v", authorization, body)
	}
	if channel := out.(map[string]any)["channel"].(map[string]any); channel["id"] != "channel-1" {
		t.Fatalf("channel = %#v", channel)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "pushinator.send_notification",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"channelId": "channel-1", "content": "hello"},
	})
	if err != nil || out.(map[string]any)["message"] != "sent" {
		t.Fatalf("send_notification: %#v %v", out, err)
	}
	if paths[1] != "/api/v2/notifications/send" {
		t.Fatalf("paths = %#v", paths)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pushinator.create_channel"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pushinator.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	failureServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"success":false,"message":"boom"}`)
	})
	executor.client, executor.baseURL = failureServer.Client(), failureServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "pushinator.create_channel",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"name": "alerts"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	invalidServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "not json")
	})
	executor.client, executor.baseURL = invalidServer.Client(), invalidServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "pushinator.create_channel",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"name": "alerts"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
