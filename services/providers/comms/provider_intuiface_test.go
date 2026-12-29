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

func TestIntuifaceExecutorActions(t *testing.T) {
	t.Parallel()
	var queries []string
	var apiKey string
	executor := NewIntuifaceExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		apiKey = r.Header.Get("x-api-key")
		status := "connectedExperiences"
		if r.URL.Path == "/sendMessage" {
			status = "sent"
		}
		_, _ = io.WriteString(w, `{"status":"`+status+`","experienceCount":1}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "intuiface.list_available_experiences",
		Input:       map[string]any{"playerTags": []any{"lobby"}},
		Credentials: creds,
	}); err != nil {
		t.Fatalf("list: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "intuiface.send_message",
		Input:       map[string]any{"message": "hello", "parameter1": "42"},
		Credentials: creds,
	}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if apiKey != "secret" {
		t.Fatalf("x-api-key = %q", apiKey)
	}
	if !strings.Contains(queries[0], "playerTags=lobby") || !strings.Contains(queries[1], "message=hello") {
		t.Fatalf("queries = %#v", queries)
	}
}

func TestIntuifaceExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIntuifaceExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "intuiface.list_available_experiences", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "intuiface.send_message", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "intuiface.unknown", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestIntuifaceExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIntuifaceExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid key secret"}`)
	}).Client()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "intuiface.list_available_experiences", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
