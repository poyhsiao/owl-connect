package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func mailblusterTestExecutor(t *testing.T, handler http.HandlerFunc) *mailblusterExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailblusterExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailblusterExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := mailblusterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"fields":[{"id":1}]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"mailbluster.list_fields", nil, "GET /api/fields"},
		{"mailbluster.create_lead", map[string]any{"email": "a@b.co", "subscribed": true, "tags": []any{"vip"}}, "POST /api/leads"},
		{"mailbluster.get_lead", map[string]any{"lead_hash": "a b"}, "GET /api/leads/a%20b"},
		{"mailbluster.update_lead", map[string]any{"lead_hash": "h1", "firstName": "A"}, "PUT /api/leads/h1"},
		{"mailbluster.delete_lead", map[string]any{"lead_hash": "h1"}, "DELETE /api/leads/h1"},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if strings.Join(calls, ",") != "GET /api/fields,POST /api/leads,GET /api/leads/a b,PUT /api/leads/h1,DELETE /api/leads/h1" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestMailblusterExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := mailblusterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "mailbluster.list_fields", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"mailbluster.create_lead", map[string]any{"email": "a@b.co"}, "invalid_input"},
		{"mailbluster.update_lead", nil, "invalid_input"},
		{"mailbluster.get_lead", map[string]any{"lead_hash": ""}, "invalid_input"},
		{"mailbluster.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = mailblusterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"rate limit for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailbluster.list_fields", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
