package comms

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const heartbeatTestCredentials = `{"apiKey":"hb_secret"}`

func newHeartbeatTestExecutor(t *testing.T, handler http.HandlerFunc) *heartbeatExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHeartbeatExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHeartbeatActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newHeartbeatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer hb_secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/users" || r.URL.Path == "/find/users" || r.URL.Path == "/events" {
			_, _ = io.WriteString(w, `[{"id":"u_1"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"obj_1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heartbeat.list_users", Credentials: heartbeatTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["users"].([]any)) != 1 {
		t.Fatalf("list_users = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heartbeat.find_users_by_email", Credentials: heartbeatTestCredentials,
		Input: map[string]any{"email": "a@example.com"},
	})
	if err != nil || len(out.(map[string]any)["users"].([]any)) != 1 {
		t.Fatalf("find_users_by_email = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heartbeat.get_group", Credentials: heartbeatTestCredentials,
		Input: map[string]any{"groupId": "g 1"},
	})
	if err != nil || out.(map[string]any)["group"].(map[string]any)["id"] != "obj_1" {
		t.Fatalf("get_group = %#v, %v", out, err)
	}
	if len(seen) != 3 || seen[0] != "GET /users" ||
		!strings.Contains(seen[1], "email=a%40example.com") || seen[2] != "GET /groups/g%201" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHeartbeatValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHeartbeatTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad hb_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heartbeat.get_user", Credentials: heartbeatTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "heartbeat.list_channels", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heartbeat.list_channels", Credentials: heartbeatTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hb_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "heartbeat.unknown", Credentials: heartbeatTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
