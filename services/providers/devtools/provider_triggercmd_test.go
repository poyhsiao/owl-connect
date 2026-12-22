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

func TestTriggercmdExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var triggerBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/api/command/list":
			_, _ = io.WriteString(w, `{"records":[{"name":"lamp","computer":"desk"}]}`)
		case "/api/run/trigger":
			_ = json.NewDecoder(r.Body).Decode(&triggerBody)
			_, _ = io.WriteString(w, `{"result":"ok"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewTriggercmdExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "triggercmd.list_commands",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("list_commands: %v", err)
	}
	if authorization != "Bearer secret" || len(out.(map[string]any)["records"].([]any)) != 1 {
		t.Fatalf("authorization = %q, out = %#v", authorization, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "triggercmd.trigger_command",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"computer": "desk", "trigger": "lamp", "params": "on"},
	})
	if err != nil || out.(map[string]any)["result"] != "ok" {
		t.Fatalf("trigger_command: %#v %v", out, err)
	}
	if triggerBody["computer"] != "desk" || triggerBody["params"] != "on" {
		t.Fatalf("body = %#v", triggerBody)
	}

	textServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/plain")
		_, _ = io.WriteString(w, "triggered")
	})
	executor.client, executor.baseURL = textServer.Client(), textServer.URL
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "triggercmd.trigger_command",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"computer": "desk", "trigger": "lamp"},
	})
	if err != nil || out.(map[string]any)["message"] != "triggered" {
		t.Fatalf("text trigger: %#v %v", out, err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "triggercmd.list_commands"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "triggercmd.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad token"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "triggercmd.list_commands", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	invalidServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"records":"nope"}`)
	})
	executor.client, executor.baseURL = invalidServer.Client(), invalidServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "triggercmd.list_commands", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
