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

const mailcoachCredentials = `{"apiKey":"coach-secret","baseUrl":"https://demo.mailcoach.app"}`

func newMailcoachTestExecutor(t *testing.T, handler http.HandlerFunc) *mailcoachExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailcoachExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true

	return executor
}

func TestMailcoachActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newMailcoachTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailcoach.list_email_lists", map[string]any{"search": "news", "page": 2}},
		{"mailcoach.get_email_list", map[string]any{"email_list_uuid": "l1"}},
		{"mailcoach.create_email_list", map[string]any{"name": "News", "default_from_email": "a@b.com"}},
		{"mailcoach.update_email_list", map[string]any{"email_list_uuid": "l1", "name": "News", "default_from_email": "a@b.com"}},
		{"mailcoach.delete_email_list", map[string]any{"email_list_uuid": "l1"}},
		{"mailcoach.list_subscribers", map[string]any{"email_list_uuid": "l1"}},
		{"mailcoach.get_subscriber", map[string]any{"subscriber_uuid": "s1"}},
		{"mailcoach.subscribe", map[string]any{"email_list_uuid": "l1", "email": "a@b.com", "strict": true}},
		{"mailcoach.update_subscriber", map[string]any{"subscriber_uuid": "s1", "email": "a@b.com"}},
		{"mailcoach.delete_subscriber", map[string]any{"subscriber_uuid": "s1"}},
		{"mailcoach.confirm_subscriber", map[string]any{"subscriber_uuid": "s1"}},
		{"mailcoach.unsubscribe_subscriber", map[string]any{"subscriber_uuid": "s1"}},
		{"mailcoach.resend_subscriber_confirmation", map[string]any{"subscriber_uuid": "s1"}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailcoachCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	if authorization != "Bearer coach-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if bodies["POST /api/email-lists"]["default_from_email"] != "a@b.com" {
		t.Fatalf("create list body = %#v", bodies["POST /api/email-lists"])
	}
	if !strings.Contains(calls[7], "strict=true") {
		t.Fatalf("subscribe call = %q", calls[7])
	}
	if calls[11] != "POST /api/subscribers/s1/unsubscribe" {
		t.Fatalf("unsubscribe call = %q", calls[11])
	}
}

func TestMailcoachValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailcoachTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailcoach.get_email_list"},
		{ActionID: "mailcoach.create_email_list", Input: map[string]any{"name": "News"}},
		{ActionID: "mailcoach.subscribe", Input: map[string]any{"email_list_uuid": "l1"}},
		{ActionID: "mailcoach.confirm_subscriber"},
	} {
		request.Credentials = mailcoachCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailcoach.unknown", Credentials: mailcoachCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	for _, credentials := range []string{
		`{}`,
		`{"apiKey":"coach-secret"}`,
		`{"apiKey":"coach-secret","baseUrl":"http://demo.mailcoach.app"}`,
		`{"apiKey":"coach-secret","baseUrl":"https://user:pass@demo.mailcoach.app"}`,
	} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailcoach.list_email_lists", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestMailcoachUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bearer coach-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailcoachTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailcoach.list_email_lists", Credentials: mailcoachCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "coach-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
