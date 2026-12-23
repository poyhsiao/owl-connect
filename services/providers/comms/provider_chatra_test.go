package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newChatraTestExecutor(t *testing.T, handler http.HandlerFunc) *chatraExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)

	return &chatraExecutor{client: server.Client(), baseURL: server.URL}
}

func TestChatraActions(t *testing.T) {
	t.Parallel()

	var lastMethod, lastPath, lastAuthorization string
	var lastBody map[string]any
	executor := newChatraTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastAuthorization = r.Method, r.URL.Path, r.Header.Get("authorization")
		lastBody = nil
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		switch r.URL.Path {
		case "/messages/":
			_, _ = io.WriteString(w, `{"id":"m1","type":"agent","text":"hello"}`)
		case "/messages/m1":
			_, _ = io.WriteString(w, `{"id":"m1","type":"agent","text":"edited"}`)
		case "/pushedMessages/p1":
			_, _ = io.WriteString(w, `{"id":"p1","type":"agent","text":"pushed"}`)
		case "/clients/c1":
			_, _ = io.WriteString(w, `{"id":"c1","displayedName":"Alice"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	credentials := `{"apiKey":"private","publicKey":"public"}`
	wantAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("public:private"))

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chatra.send_message",
		Input:       map[string]any{"clientId": "c1", "text": "hello", "agentId": "a1"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("send_message: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/messages/" || lastAuthorization != wantAuthorization {
		t.Fatalf("send request = %s %s %q", lastMethod, lastPath, lastAuthorization)
	}
	if lastBody["clientId"] != "c1" || lastBody["text"] != "hello" || lastBody["agentId"] != "a1" {
		t.Fatalf("send body = %#v", lastBody)
	}
	if out.(map[string]any)["id"] != "m1" {
		t.Fatalf("send response = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chatra.update_message",
		Input:       map[string]any{"id": "m1", "text": "edited"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("update_message: %v", err)
	}
	if lastMethod != http.MethodPut || lastPath != "/messages/m1" || lastBody["text"] != "edited" {
		t.Fatalf("update request = %s %s %#v", lastMethod, lastPath, lastBody)
	}
	if _, ok := lastBody["id"]; ok {
		t.Fatalf("update body should not include the path id: %#v", lastBody)
	}
	if out.(map[string]any)["text"] != "edited" {
		t.Fatalf("update response = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chatra.delete_message",
		Input:       map[string]any{"id": "m1"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("delete_message: %v", err)
	}
	if lastMethod != http.MethodDelete || lastPath != "/messages/m1" || lastBody != nil {
		t.Fatalf("delete request = %s %s %#v", lastMethod, lastPath, lastBody)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "chatra.update_client",
		Input:       map[string]any{"clientId": "c1", "name": "Alice", "email": nil},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update_client: %v", err)
	}
	if lastMethod != http.MethodPut || lastPath != "/clients/c1" {
		t.Fatalf("client request = %s %s", lastMethod, lastPath)
	}
	if lastBody["name"] != "Alice" || lastBody["email"] != nil {
		t.Fatalf("client body = %#v", lastBody)
	}
	if _, ok := lastBody["clientId"]; ok {
		t.Fatalf("client body should not include clientId: %#v", lastBody)
	}

	identity, err := executor.QueryIdentity(ctx, credentials)
	if err != nil || identity != "chatra:api_key" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
}

func TestChatraErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := `{"id":"m1"}`
	executor := newChatraTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upstream said no"}`)
			return
		}
		_, _ = io.WriteString(w, body)
	})
	ctx := context.Background()
	credentials := `{"apiKey":"private","publicKey":"public"}`

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"chatra.send_message", map[string]any{"text": "hello", "agentId": "a1"}},
		{"chatra.send_message", map[string]any{"clientId": "c1", "text": "hello"}},
		{"chatra.send_message", map[string]any{"clientId": "c1", "text": "hello", "agentId": "a1", "agentEmail": "a@b.c"}},
		{"chatra.send_pushed_message", map[string]any{"clientId": "c1", "text": "hello", "agentId": "a1", "groupId": "g1"}},
		{"chatra.get_message", map[string]any{}},
		{"chatra.get_message", map[string]any{"id": "."}},
		{"chatra.get_message", map[string]any{"id": ".."}},
		{"chatra.update_client", map[string]any{"clientId": "c1"}},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: test.action, Input: test.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatra.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, credential := range []string{"", "not-json", `{"publicKey":"public"}`, `{"apiKey":"private"}`} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatra.get_message", Input: map[string]any{"id": "m1"}, Credentials: credential})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "provider_error"},
		{http.StatusInternalServerError, "provider_error"},
		{http.StatusTooManyRequests, "rate_limited"},
	} {
		status = test.status
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatra.get_message", Input: map[string]any{"id": "m1"}, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	body = `[]`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "chatra.get_message", Input: map[string]any{"id": "m1"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
