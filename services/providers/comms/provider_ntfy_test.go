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

func TestNtfyExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var publishBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/account":
			_, _ = io.WriteString(w, `{"username":"alice","role":"user","provisioned":true,"tier":{"name":"free"},"stats":{"messages":3}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/":
			_ = json.NewDecoder(r.Body).Decode(&publishBody)
			_, _ = io.WriteString(w, `{"id":"m1","time":1700000000,"event":"message","topic":"alerts","title":"hi","message":"hello","priority":3,"tags":["x"],"content_type":"text/plain"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"missing"}`)
		}
	})

	executor := NewNtfyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ntfy.get_account",
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	account := out.(map[string]any)
	if authorization != "Bearer secret" || account["username"] != "alice" || account["provisioned"] != true {
		t.Fatalf("authorization = %q, account = %#v", authorization, account)
	}
	if _, ok := account["raw"]; !ok {
		t.Fatalf("account = %#v", account)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ntfy.publish_message",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"topic": "alerts", "message": "hello", "title": "hi", "tags": []any{"x"}},
	})
	if err != nil {
		t.Fatalf("publish_message: %v", err)
	}
	message := out.(map[string]any)
	if message["id"] != "m1" || message["topic"] != "alerts" || publishBody["message"] != "hello" {
		t.Fatalf("message = %#v, body = %#v", message, publishBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ntfy.get_account"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ntfy.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"slow down"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ntfy.get_account", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	invalidServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "not json")
	})
	executor.client, executor.baseURL = invalidServer.Client(), invalidServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ntfy.get_account", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
