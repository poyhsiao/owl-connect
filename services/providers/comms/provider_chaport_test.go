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

func newChaportTestExecutor(t *testing.T, handler http.HandlerFunc) *chaportExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)

	return &chaportExecutor{client: server.Client(), baseURL: server.URL}
}

func TestChaportActions(t *testing.T) {
	t.Parallel()

	var lastPath, lastQuery string
	executor := newChaportTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/visitors":
			_, _ = io.WriteString(w, `{"result":[{"id":"v1"}],"links":{"next":"/visitors?page=3"}}`)
		case "/visitors/v1":
			_, _ = io.WriteString(w, `{"result":{"id":"v1","name":"Visitor"}}`)
		case "/visitors/v1/chats":
			_, _ = io.WriteString(w, `{"result":{"id":5},"links":{"older":"/visitors/v1/chats/4"}}`)
		case "/visitors/v1/chats/5/events":
			_, _ = io.WriteString(w, `{"result":{"events":[{"type":"message"},{"type":"typing"},[{"type":"message"}]]}}`)
		case "/me.json":
			_, _ = io.WriteString(w, `{"id":"user-1"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chaport.list_visitors",
		Input:       map[string]any{"page": float64(2)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_visitors: %v", err)
	}
	if lastPath != "/visitors" || lastQuery != "page=2" {
		t.Fatalf("list request = %s?%s", lastPath, lastQuery)
	}
	if out.(map[string]any)["result"].([]any)[0].(map[string]any)["id"] != "v1" {
		t.Fatalf("list_visitors = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chaport.get_visitor",
		Input:       map[string]any{"visitorId": "v1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_visitor: %v", err)
	}
	if lastPath != "/visitors/v1" || out.(map[string]any)["result"].(map[string]any)["name"] != "Visitor" {
		t.Fatalf("get_visitor = %s %#v", lastPath, out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chaport.get_latest_chat",
		Input:       map[string]any{"visitorId": "v1", "transcript": true},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("get_latest_chat: %v", err)
	}
	if lastPath != "/visitors/v1/chats" || lastQuery != "transcript=true" {
		t.Fatalf("latest chat request = %s?%s", lastPath, lastQuery)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chaport.list_chat_events",
		Input:       map[string]any{"visitorId": "v1", "chatId": float64(5), "eventTypes": []any{"message"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_chat_events: %v", err)
	}
	events := out.(map[string]any)["result"].(map[string]any)["events"].([]any)
	if len(events) != 2 || events[0].(map[string]any)["type"] != "message" || events[1].(map[string]any)["type"] != "message" {
		t.Fatalf("filtered events = %#v", events)
	}

	identity, err := executor.QueryIdentity(ctx, credentials)
	if err != nil || identity != "chaport:api_key" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
}

func TestChaportErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := `{"result":{}}`
	executor := newChaportTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"message":"upstream said no"}}`)
			return
		}
		_, _ = io.WriteString(w, body)
	})
	ctx := context.Background()
	credentials := `{"apiKey":"secret"}`

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chaport.get_visitor", map[string]any{}},
		{"chaport.get_visitor", map[string]any{"visitorId": "."}},
		{"chaport.get_visitor", map[string]any{"visitorId": ".."}},
		{"chaport.get_chat", map[string]any{"visitorId": "v1"}},
		{"chaport.get_chat_event", map[string]any{"visitorId": "v1", "chatId": float64(5)}},
		{"chaport.list_visitors", map[string]any{"page": "two"}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: test.action, Input: test.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chaport.unknown", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, credential := range []string{"", "not-json", `{"token":"secret"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chaport.list_visitors", Input: map[string]any{}, Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "provider_error"},
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chaport.list_visitors", Input: map[string]any{}, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	body = `not json`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chaport.list_visitors", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	body = `[]`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chaport.list_visitors", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestChaportIdentityRejectsCredential(t *testing.T) {
	t.Parallel()

	executor := newChaportTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad token"}`)
	})

	_, err := executor.QueryIdentity(context.Background(), `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestChaportIdentityRedactsAPIKeyInUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newChaportTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"Invalid Bearer token: secret"}`)
	})

	_, err := executor.QueryIdentity(context.Background(), `{"apiKey":"secret"}`)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("apiKey leaked in error: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
