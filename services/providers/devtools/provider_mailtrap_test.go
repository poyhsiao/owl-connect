package devtools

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

const mailtrapCredentials = `{"apiKey":"trap-secret","accountId":42}`

func newMailtrapTestExecutor(t *testing.T, handler http.HandlerFunc) *mailtrapExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailtrapExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailtrapActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newMailtrapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		if strings.Contains(r.URL.Path, "body.htmlsource") {
			_, _ = io.WriteString(w, "<p>hello</p>")
			return
		}
		isContact := strings.Contains(r.URL.Path, "/contacts") &&
			!strings.Contains(r.URL.Path, "/contacts/lists") &&
			!strings.Contains(r.URL.Path, "/contacts/fields") &&
			!strings.Contains(r.URL.Path, "/contacts/imports") &&
			!strings.Contains(r.URL.Path, "/contacts/exports")
		if isContact && r.Method != http.MethodDelete {
			_, _ = io.WriteString(w, `{"data":{"id":1,"email":"a@b.com"},"action":"updated"}`)
			return
		}
		if strings.Contains(r.URL.Path, "/sending_domains") && r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/sending_domains") {
			_, _ = io.WriteString(w, `{"data":[{"id":1,"domain_name":"example.com"}]}`)
			return
		}
		if r.Method == http.MethodDelete {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		collection := r.URL.Path == "/api/accounts" || r.Method == http.MethodGet && (strings.HasSuffix(r.URL.Path, "/projects") ||
			strings.HasSuffix(r.URL.Path, "/inboxes") ||
			strings.HasSuffix(r.URL.Path, "/messages") ||
			strings.HasSuffix(r.URL.Path, "/contacts/lists") ||
			strings.HasSuffix(r.URL.Path, "/contacts/fields") ||
			strings.HasSuffix(r.URL.Path, "/contacts/imports") ||
			strings.HasSuffix(r.URL.Path, "/contacts/exports") ||
			strings.HasSuffix(r.URL.Path, "/email_templates") ||
			strings.HasSuffix(r.URL.Path, "/suppressions") ||
			strings.HasSuffix(r.URL.Path, "/permissions/resources") ||
			strings.Contains(r.URL.Path, "/stats/"))
		if collection {
			_, _ = io.WriteString(w, `[{"id":1}]`)
			return
		}
		_, _ = io.WriteString(w, `{"id":1,"name":"Resource"}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailtrap.list_accounts", nil},
		{"mailtrap.list_projects", nil},
		{"mailtrap.get_project", map[string]any{"projectId": 1}},
		{"mailtrap.update_project", map[string]any{"projectId": 1, "project": map[string]any{"name": "P"}}},
		{"mailtrap.delete_project", map[string]any{"projectId": 1}},
		{"mailtrap.list_inboxes", nil},
		{"mailtrap.get_inbox", map[string]any{"inboxId": 2}},
		{"mailtrap.update_inbox", map[string]any{"inboxId": 2, "inbox": map[string]any{"name": "In"}}},
		{"mailtrap.clean_inbox", map[string]any{"inboxId": 2}},
		{"mailtrap.mark_inbox_as_read", map[string]any{"inboxId": 2}},
		{"mailtrap.reset_inbox_credentials", map[string]any{"inboxId": 2}},
		{"mailtrap.list_messages", map[string]any{"inboxId": 2, "page": 1}},
		{"mailtrap.get_message", map[string]any{"inboxId": 2, "messageId": 3}},
		{"mailtrap.get_message_html_source", map[string]any{"inboxId": 2, "messageId": 3}},
		{"mailtrap.create_contact", map[string]any{"contact": map[string]any{"email": "a@b.com", "listIds": []any{1}}}},
		{"mailtrap.get_contact", map[string]any{"contactIdentifier": "a@b.com"}},
		{"mailtrap.update_contact", map[string]any{"contactIdentifier": "a@b.com", "contact": map[string]any{"unsubscribed": true}}},
		{"mailtrap.delete_contact", map[string]any{"contactIdentifier": "a@b.com"}},
		{"mailtrap.list_contact_lists", nil},
		{"mailtrap.get_contact_list", map[string]any{"listId": 4}},
		{"mailtrap.create_contact_list", map[string]any{"name": "List"}},
		{"mailtrap.update_contact_list", map[string]any{"listId": 4, "name": "List2"}},
		{"mailtrap.delete_contact_list", map[string]any{"listId": 4}},
		{"mailtrap.list_contact_fields", nil},
		{"mailtrap.get_contact_field", map[string]any{"fieldId": 5}},
		{"mailtrap.create_contact_field", map[string]any{"name": "Age", "dataType": "number", "mergeTag": "age"}},
		{"mailtrap.update_contact_field", map[string]any{"fieldId": 5, "name": "Years"}},
		{"mailtrap.delete_contact_field", map[string]any{"fieldId": 5}},
		{"mailtrap.import_contacts", map[string]any{"contacts": []any{map[string]any{"email": "a@b.com"}}}},
		{"mailtrap.get_contact_import", map[string]any{"importId": 6}},
		{"mailtrap.create_contact_export", map[string]any{"filters": []any{map[string]any{"field": "email"}}}},
		{"mailtrap.get_contact_export", map[string]any{"exportId": 7}},
		{"mailtrap.create_contact_event", map[string]any{"contactIdentifier": "a@b.com", "name": "open"}},
		{"mailtrap.list_email_templates", nil},
		{"mailtrap.get_email_template", map[string]any{"emailTemplateId": 8}},
		{"mailtrap.create_email_template", map[string]any{"emailTemplate": map[string]any{"name": "T", "subject": "Hi"}}},
		{"mailtrap.update_email_template", map[string]any{"emailTemplateId": 8, "emailTemplate": map[string]any{"name": "T2"}}},
		{"mailtrap.delete_email_template", map[string]any{"emailTemplateId": 8}},
		{"mailtrap.list_sending_domains", nil},
		{"mailtrap.get_sending_domain", map[string]any{"sendingDomainId": 9}},
		{"mailtrap.create_sending_domain", map[string]any{"sendingDomain": map[string]any{"domainName": "example.com"}}},
		{"mailtrap.delete_sending_domain", map[string]any{"sendingDomainId": 9}},
		{"mailtrap.list_suppressions", map[string]any{"email": "a@b.com"}},
		{"mailtrap.get_sending_stats", map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-02"}},
		{"mailtrap.get_sending_stats_by_date", map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-02"}},
		{"mailtrap.get_sending_stats_by_domains", map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-02"}},
		{"mailtrap.get_sending_stats_by_categories", map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-02"}},
		{"mailtrap.get_sending_stats_by_esp", map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-02"}},
		{"mailtrap.get_permission_resources", nil},
		{"mailtrap.get_billing_usage", nil},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailtrapCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
		if out.(map[string]any)["accountId"] == nil && tc.action != "mailtrap.list_accounts" {
			t.Fatalf("%s: missing accountId", tc.action)
		}
	}
	if authorization != "Bearer trap-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if calls[0] != "GET /api/accounts" || calls[1] != "GET /api/accounts/42/projects" {
		t.Fatalf("first calls = %#v", calls[:2])
	}
	if bodies["PATCH /api/accounts/42/projects/1"]["project"].(map[string]any)["name"] != "P" {
		t.Fatalf("project body = %#v", bodies["PATCH /api/accounts/42/projects/1"])
	}
	if bodies["POST /api/accounts/42/contacts"]["contact"].(map[string]any)["list_ids"] == nil {
		t.Fatalf("contact body = %#v", bodies["POST /api/accounts/42/contacts"])
	}
}

func TestMailtrapValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailtrapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailtrap.get_project"},
		{ActionID: "mailtrap.update_project", Input: map[string]any{"projectId": 1}},
		{ActionID: "mailtrap.create_contact", Input: map[string]any{"contact": map[string]any{}}},
		{ActionID: "mailtrap.get_sending_stats", Input: map[string]any{"startDate": "2026-01-01"}},
		{ActionID: "mailtrap.import_contacts", Input: map[string]any{"contacts": []any{map[string]any{}}}},
	} {
		request.Credentials = mailtrapCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailtrap.unknown", Credentials: mailtrapCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mailtrap.list_projects", Credentials: `{"apiKey":"trap-secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailtrap.list_accounts"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailtrapUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"errors":[{"message":"invalid"}]}`, "invalid_input", http.StatusUnprocessableEntity},
		{"not found", http.StatusNotFound, `{"message":"missing"}`, "provider_error", http.StatusNotFound},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bearer trap-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailtrapTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailtrap.list_accounts", Credentials: mailtrapCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "trap-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
