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

func loopsTestExecutor(t *testing.T, handler http.HandlerFunc) *loopsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLoopsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLoopsExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := loopsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"success":true}`)
	})
	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"loops.create_contact", map[string]any{"email": "a@b.co", "customProperties": map[string]any{"plan": "pro"}}, "POST /contacts/create"},
		{"loops.update_contact", map[string]any{"email": "a@b.co", "firstName": "A"}, "PUT /contacts/update"},
		{"loops.find_contact", map[string]any{"email": "a@b.co"}, "GET /contacts/find?email=a%40b.co"},
		{"loops.delete_contact", map[string]any{"userId": "u1"}, "POST /contacts/delete"},
		{"loops.create_contact_property", map[string]any{"name": "plan", "type": "string"}, "POST /contacts/properties"},
		{"loops.list_contact_properties", map[string]any{"list": "custom"}, "GET /contacts/properties?list=custom"},
		{"loops.list_mailing_lists", nil, "GET /lists"},
		{"loops.send_event", map[string]any{"eventName": "signup", "email": "a@b.co", "eventProperties": map[string]any{"source": "web"}}, "POST /events/send"},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if strings.Join(calls, ",") != "POST /contacts/create,PUT /contacts/update,GET /contacts/find?email=a%40b.co,POST /contacts/delete,POST /contacts/properties,GET /contacts/properties?list=custom,GET /lists,POST /events/send" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestLoopsExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := loopsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "loops.list_mailing_lists", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"loops.create_contact", nil, "invalid_input"},
		{"loops.find_contact", nil, "invalid_input"},
		{"loops.find_contact", map[string]any{"email": "a@b.co", "userId": "u1"}, "invalid_input"},
		{"loops.delete_contact", nil, "invalid_input"},
		{"loops.send_event", nil, "invalid_input"},
		{"loops.create_contact_property", map[string]any{"name": "p", "type": "bad"}, "invalid_input"},
		{"loops.list_contact_properties", map[string]any{"list": "bad"}, "invalid_input"},
		{"loops.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = loopsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"limit for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "loops.list_mailing_lists", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
