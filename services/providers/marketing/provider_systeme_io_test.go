package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const systemeIoTestCredentials = `{"apiKey":"sys-secret"}`

func newSystemeIoTestExecutor(t *testing.T, handler http.HandlerFunc) *systemeIoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSystemeIoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSystemeIoActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "systeme_io.list_contacts", method: http.MethodGet, wantPath: "/api/contacts", response: `{"items":[{"id":1}],"hasMore":false}`},
		{action: "systeme_io.get_contact", input: map[string]any{"contactId": "1"}, method: http.MethodGet, wantPath: "/api/contacts/1", response: `{"id":1}`},
		{action: "systeme_io.create_contact", input: map[string]any{"email": "a@b.com"}, method: http.MethodPost, wantPath: "/api/contacts", response: `{"id":1}`},
		{action: "systeme_io.update_contact", input: map[string]any{"contactId": "1"}, method: http.MethodPatch, wantPath: "/api/contacts/1", response: `{"id":1}`},
		{action: "systeme_io.delete_contact", input: map[string]any{"contactId": "1"}, method: http.MethodDelete, wantPath: "/api/contacts/1", response: ``},
		{action: "systeme_io.attach_contact_tag", input: map[string]any{"contactId": "1", "tagId": "2"}, method: http.MethodPost, wantPath: "/api/contacts/1/tags", response: `{}`},
		{action: "systeme_io.detach_contact_tag", input: map[string]any{"contactId": "1", "tagId": "2"}, method: http.MethodDelete, wantPath: "/api/contacts/1/tags/2", response: ``},
		{action: "systeme_io.list_contact_fields", method: http.MethodGet, wantPath: "/api/contact_fields", response: `{"items":[]}`},
		{action: "systeme_io.list_tags", method: http.MethodGet, wantPath: "/api/tags", response: `{"items":[]}`},
		{action: "systeme_io.get_tag", input: map[string]any{"tagId": "2"}, method: http.MethodGet, wantPath: "/api/tags/2", response: `{"id":2}`},
		{action: "systeme_io.create_tag", input: map[string]any{"name": "VIP"}, method: http.MethodPost, wantPath: "/api/tags", response: `{"id":2}`},
		{action: "systeme_io.delete_tag", input: map[string]any{"tagId": "2"}, method: http.MethodDelete, wantPath: "/api/tags/2", response: ``},
		{action: "systeme_io.update_tag", input: map[string]any{"tagId": "2", "name": "VIP2"}, method: http.MethodPut, wantPath: "/api/tags/2", response: `{"id":2}`},
		{action: "systeme_io.list_webhooks", method: http.MethodGet, wantPath: "/api/webhooks", response: `{"items":[]}`},
		{action: "systeme_io.get_webhook", input: map[string]any{"webhookId": "3"}, method: http.MethodGet, wantPath: "/api/webhooks/3", response: `{"id":3}`},
		{action: "systeme_io.create_webhook", input: map[string]any{"name": "hook", "url": "https://example.com"}, method: http.MethodPost, wantPath: "/api/webhooks", response: `{"id":3}`},
		{action: "systeme_io.update_webhook", input: map[string]any{"webhookId": "3"}, method: http.MethodPatch, wantPath: "/api/webhooks/3", response: `{"id":3}`},
		{action: "systeme_io.delete_webhook", input: map[string]any{"webhookId": "3"}, method: http.MethodDelete, wantPath: "/api/webhooks/3", response: ``},
		{action: "systeme_io.list_courses", method: http.MethodGet, wantPath: "/api/school/courses", response: `{"items":[]}`},
		{action: "systeme_io.list_enrollments", input: map[string]any{"courseId": "4"}, method: http.MethodGet, wantPath: "/api/school/courses/4/enrollments", response: `{"items":[]}`},
		{action: "systeme_io.create_enrollment", input: map[string]any{"courseId": "4", "contactId": "1"}, method: http.MethodPost, wantPath: "/api/school/courses/4/enrollments", response: `{"id":5}`},
		{action: "systeme_io.delete_enrollment", input: map[string]any{"courseId": "4", "enrollmentId": "5"}, method: http.MethodDelete, wantPath: "/api/school/courses/4/enrollments/5", response: ``},
		{action: "systeme_io.list_subscriptions", method: http.MethodGet, wantPath: "/api/payment/subscriptions", response: `{"items":[]}`},
		{action: "systeme_io.cancel_subscription", input: map[string]any{"subscriptionId": "6"}, method: http.MethodPost, wantPath: "/api/payment/subscriptions/6/cancel", response: `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSystemeIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("X-Api-Key"); got != "sys-secret" {
					t.Errorf("X-Api-Key = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: systemeIoTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestSystemeIoValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSystemeIoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"sys-secret invalid"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "systeme_io.list_tags", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "systeme_io.get_contact", Credentials: systemeIoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "systeme_io.create_contact", Credentials: systemeIoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "systeme_io.list_tags", Credentials: systemeIoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sys-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "systeme_io.unknown", Credentials: systemeIoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
