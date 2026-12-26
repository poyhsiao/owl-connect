package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestInstantlyAIExecutorActions(t *testing.T) {
	t.Parallel()
	var auth string
	var lastBody map[string]any
	executor := NewInstantlyAIExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"instantly_ai.list_campaigns", map[string]any{"limit": float64(5), "status": float64(1)}},
		{"instantly_ai.get_campaign", map[string]any{"id": "c1"}},
		{"instantly_ai.list_leads", map[string]any{"limit": float64(10), "campaign": "c1"}},
		{"instantly_ai.create_lead", map[string]any{"campaign": "c1", "email": "a@b.com"}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if auth != "Bearer secret" {
		t.Fatalf("authorization = %q", auth)
	}
	if lastBody["email"] != "a@b.com" {
		t.Fatalf("body = %#v", lastBody)
	}
}

func TestInstantlyAIExecutorValidation(t *testing.T) {
	t.Parallel()
	executor := NewInstantlyAIExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	creds := `{"apiKey":"secret"}`
	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "instantly_ai.list_campaigns", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"instantly_ai.get_campaign", map[string]any{}},
		{"instantly_ai.create_lead", map[string]any{"email": "a@b.com"}},
		{"instantly_ai.create_lead", map[string]any{"campaign": "c1"}},
		{"instantly_ai.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestInstantlyAIExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewInstantlyAIExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"rate limit for secret"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "instantly_ai.list_campaigns", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
