package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ablyTestCredentials = `{"apiKey":"test-key"}`

func newAblyTestExecutor(t *testing.T, handler http.HandlerFunc) *ablyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAblyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAblyCreateChannel(t *testing.T) {
	t.Parallel()

	var authorization, accept string
	executor := newAblyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, accept = r.Header.Get("Authorization"), r.Header.Get("accept")
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/channels/my%20channel" {
			t.Errorf("request = %s %s", r.Method, r.URL.EscapedPath())
		}
		_, _ = io.WriteString(w, `{"channelId":"my channel","status":{"isActive":true}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.create_channel",
		Input:       map[string]any{"channel_id": "my channel"},
		Credentials: ablyTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_channel: %v", err)
	}
	if authorization != "Basic dGVzdC1rZXk=" || accept != "application/json" {
		t.Fatalf("headers = authorization %q, accept %q", authorization, accept)
	}
	payload := out.(map[string]any)
	if payload["channel_id"] != "my channel" {
		t.Fatalf("payload = %#v", payload)
	}
	if payload["channel"].(map[string]any)["channelId"] != "my channel" {
		t.Fatalf("channel = %#v", payload["channel"])
	}
}

func TestAblyBatchPresenceUsesSeparatorAndLinks(t *testing.T) {
	t.Parallel()

	var query string
	executor := newAblyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Header().Set("link", `<https://main.realtime.ably.net/presence?first>; rel="first", <https://main.realtime.ably.net/presence?next>; rel="next"`)
		_, _ = io.WriteString(w, `[{"channel":"one","presence":[{"id":"1"}]},{"channel":"two","presence":[]}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.batch_presence",
		Input:       map[string]any{"channels": "one|two", "separator": "|"},
		Credentials: ablyTestCredentials,
	})
	if err != nil {
		t.Fatalf("batch_presence: %v", err)
	}
	if query != "channels=one%7Ctwo&separator=%7C" {
		t.Fatalf("query = %q", query)
	}
	payload := out.(map[string]any)
	if len(payload["results"].([]any)) != 2 {
		t.Fatalf("results = %#v", payload["results"])
	}
	links := payload["links"].(map[string]string)
	if links["first"] != "https://main.realtime.ably.net/presence?first" || links["next"] != "https://main.realtime.ably.net/presence?next" {
		t.Fatalf("links = %#v", links)
	}
}

func TestAblyPublishMessage(t *testing.T) {
	t.Parallel()

	var body map[string]any
	var contentType string
	executor := newAblyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		contentType = r.Header.Get("content-type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Method != http.MethodPost || r.URL.Path != "/channels/room/messages" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"channel":"room","messageId":"abc"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ably.publish_message_to_channel",
		Input: map[string]any{
			"channel_id": "room",
			"data":       map[string]any{"text": "hello"},
			"name":       "greeting",
			"extras":     map[string]any{"push": map[string]any{"notification": map[string]any{"title": "hi"}}},
		},
		Credentials: ablyTestCredentials,
	})
	if err != nil {
		t.Fatalf("publish_message_to_channel: %v", err)
	}
	if contentType != "application/json" {
		t.Fatalf("content-type = %q", contentType)
	}
	if body["name"] != "greeting" || body["data"].(map[string]any)["text"] != "hello" {
		t.Fatalf("body = %#v", body)
	}
	if _, ok := body["extras"].(map[string]any); !ok {
		t.Fatalf("extras = %#v", body["extras"])
	}
	result := out.(map[string]any)["result"].(map[string]any)
	if result["messageId"] != "abc" {
		t.Fatalf("result = %#v", result)
	}
}

func TestAblyServiceTime(t *testing.T) {
	t.Parallel()

	executor := newAblyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[1700000000000]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.get_service_time",
		Credentials: ablyTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_service_time: %v", err)
	}
	if out.(map[string]any)["time"] != float64(1700000000000) {
		t.Fatalf("time = %#v", out)
	}
}

func TestAblyErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusNotFound
	executor := newAblyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"channel missing"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.get_channel_details",
		Input:       map[string]any{"channel_id": "missing"},
		Credentials: ablyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.get_channel_details",
		Input:       map[string]any{"channel_id": "missing"},
		Credentials: ablyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusUnauthorized
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.get_channel_details",
		Input:       map[string]any{"channel_id": "missing"},
		Credentials: ablyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestAblyInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAblyTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.create_channel",
		Credentials: ablyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ably.get_service_time",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.delete_channel_subscription",
		Credentials: ablyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ably.unknown",
		Credentials: ablyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
