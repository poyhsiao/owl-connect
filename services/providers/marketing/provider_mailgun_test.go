package marketing

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mailgunCredentials = `{"apiKey":"key-mailgun-secret"}`

func newMailgunTestExecutor(t *testing.T, handler http.HandlerFunc) *mailgunExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailgunExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailgunActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var forms = map[string]url.Values{}
	executor := newMailgunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			_ = r.ParseForm()
			forms[r.Method+" "+r.URL.Path] = r.PostForm
		}
		_, _ = io.WriteString(w, `{"message":"Queued","items":[],"data":[]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailgun.list_domains", map[string]any{"limit": 5}},
		{"mailgun.get_domain", map[string]any{"domain": "example.com"}},
		{"mailgun.verify_domain", map[string]any{"domain": "example.com"}},
		{"mailgun.get_domain_tracking_settings", map[string]any{"domain": "example.com"}},
		{"mailgun.update_domain_tracking_settings", map[string]any{"domain": "example.com", "click": map[string]any{"active": true}}},
		{"mailgun.send_email", map[string]any{"domain": "example.com", "from": "a@example.com", "to": []any{"b@example.com"}, "subject": "Hi", "text": "Hello"}},
		{"mailgun.list_events", map[string]any{"domain": "example.com"}},
		{"mailgun.list_suppressions", map[string]any{"domain": "example.com", "kind": "bounce"}},
		{"mailgun.get_suppression", map[string]any{"domain": "example.com", "kind": "bounce", "value": "b@example.com"}},
		{"mailgun.add_suppression", map[string]any{"domain": "example.com", "kind": "bounce", "address": "b@example.com"}},
		{"mailgun.delete_suppression", map[string]any{"domain": "example.com", "kind": "bounce", "value": "b@example.com"}},
		{"mailgun.list_templates", map[string]any{"domain": "example.com"}},
		{"mailgun.get_template", map[string]any{"domain": "example.com", "templateName": "welcome", "active": true}},
		{"mailgun.create_template", map[string]any{"domain": "example.com", "name": "welcome", "template": "<p>hi</p>"}},
		{"mailgun.list_template_versions", map[string]any{"domain": "example.com", "templateName": "welcome"}},
		{"mailgun.get_template_version", map[string]any{"domain": "example.com", "templateName": "welcome", "versionName": "v1"}},
		{"mailgun.create_template_version", map[string]any{"domain": "example.com", "templateName": "welcome", "template": "<p>v2</p>"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailgunCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	wantAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("api:key-mailgun-secret"))
	if authorization != wantAuthorization {
		t.Fatalf("authorization = %q", authorization)
	}
	if forms["POST /v3/example.com/messages"].Get("text") != "Hello" ||
		forms["POST /v3/example.com/messages"].Get("to") != "b@example.com" {
		t.Fatalf("send form = %#v", forms["POST /v3/example.com/messages"])
	}
	if forms["POST /v3/example.com/bounces"].Get("address") != "b@example.com" {
		t.Fatalf("suppression form = %#v", forms["POST /v3/example.com/bounces"])
	}
	if calls[12] != "GET /v3/example.com/templates/welcome?active=yes" {
		t.Fatalf("get_template call = %q", calls[12])
	}
}

func TestMailgunValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailgunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailgun.get_domain"},
		{ActionID: "mailgun.send_email", Input: map[string]any{"domain": "example.com"}},
		{ActionID: "mailgun.send_email", Input: map[string]any{"domain": "example.com", "text": "hi"}},
		{ActionID: "mailgun.add_suppression", Input: map[string]any{"domain": "example.com", "kind": "bounce"}},
		{ActionID: "mailgun.get_suppression", Input: map[string]any{"domain": "example.com", "kind": "unknown", "value": "a@b.com"}},
		{ActionID: "mailgun.update_domain_tracking_settings", Input: map[string]any{"domain": "example.com"}},
	} {
		request.Credentials = mailgunCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailgun.unknown", Credentials: mailgunCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailgun.list_domains", Credentials: `{"apiKey":"key-mailgun-secret","apiBaseUrl":"https://evil.test"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailgunUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"api:key-mailgun-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailgunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailgun.list_domains", Credentials: mailgunCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "key-mailgun-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
