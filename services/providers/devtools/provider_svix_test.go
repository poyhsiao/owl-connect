package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const svixTestCredentials = `{"apiKey":"sk_test_svixsecret"}`

func newSvixTestExecutor(t *testing.T, handler http.HandlerFunc) *svixExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSvixExecutor()
	executor.client, executor.baseURL, executor.overrideBaseURL = server.Client(), server.URL, true
	return executor
}

func TestSvixActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "svix.list_event_types", wantPath: "/api/v1/event-type", method: http.MethodGet, response: `{"data":[{"name":"user.created"}],"done":true,"iterator":null,"prevIterator":null}`},
		{action: "svix.get_event_type", input: map[string]any{"event_type_name": "user.created"}, wantPath: "/api/v1/event-type/user.created", method: http.MethodGet, response: `{"name":"user.created"}`},
		{action: "svix.create_event_type", input: map[string]any{"name": "user.created", "description": "Created"}, wantPath: "/api/v1/event-type", method: http.MethodPost, response: `{"name":"user.created"}`},
		{action: "svix.list_applications", wantPath: "/api/v1/app", method: http.MethodGet, response: `{"data":[{"id":"app_1"}],"done":true}`},
		{action: "svix.get_application", input: map[string]any{"app_id_or_uid": "app_1"}, wantPath: "/api/v1/app/app_1", method: http.MethodGet, response: `{"id":"app_1"}`},
		{action: "svix.create_application", input: map[string]any{"name": "My App"}, wantPath: "/api/v1/app", method: http.MethodPost, response: `{"id":"app_1"}`},
		{action: "svix.update_application", input: map[string]any{"app_id_or_uid": "app_1", "name": "New"}, wantPath: "/api/v1/app/app_1", method: http.MethodPatch, response: `{"id":"app_1"}`},
		{action: "svix.delete_application", input: map[string]any{"app_id_or_uid": "app_1"}, wantPath: "/api/v1/app/app_1", method: http.MethodDelete, response: ``},
		{action: "svix.list_endpoints", input: map[string]any{"app_id_or_uid": "app_1"}, wantPath: "/api/v1/app/app_1/endpoint", method: http.MethodGet, response: `{"data":[],"done":true}`},
		{action: "svix.get_endpoint", input: map[string]any{"app_id_or_uid": "app_1", "endpoint_id_or_uid": "ep_1"}, wantPath: "/api/v1/app/app_1/endpoint/ep_1", method: http.MethodGet, response: `{"id":"ep_1"}`},
		{action: "svix.create_endpoint", input: map[string]any{"app_id_or_uid": "app_1", "url": "https://example.com"}, wantPath: "/api/v1/app/app_1/endpoint", method: http.MethodPost, response: `{"id":"ep_1"}`},
		{action: "svix.update_endpoint", input: map[string]any{"app_id_or_uid": "app_1", "endpoint_id_or_uid": "ep_1"}, wantPath: "/api/v1/app/app_1/endpoint/ep_1", method: http.MethodPatch, response: `{"id":"ep_1"}`},
		{action: "svix.delete_endpoint", input: map[string]any{"app_id_or_uid": "app_1", "endpoint_id_or_uid": "ep_1"}, wantPath: "/api/v1/app/app_1/endpoint/ep_1", method: http.MethodDelete, response: ``},
		{action: "svix.list_messages", input: map[string]any{"app_id_or_uid": "app_1"}, wantPath: "/api/v1/app/app_1/msg", method: http.MethodGet, response: `{"data":[],"done":true}`},
		{action: "svix.get_message", input: map[string]any{"app_id_or_uid": "app_1", "message_id_or_uid": "msg_1"}, wantPath: "/api/v1/app/app_1/msg/msg_1", method: http.MethodGet, response: `{"id":"msg_1"}`},
		{action: "svix.create_message", input: map[string]any{"app_id_or_uid": "app_1", "eventType": "user.created", "payload": map[string]any{"id": 1}}, wantPath: "/api/v1/app/app_1/msg", method: http.MethodPost, response: `{"id":"msg_1"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSvixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sk_test_svixsecret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: svixTestCredentials, Input: tc.input,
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

func TestSvixValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSvixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"sk_test_svixsecret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "svix.list_applications", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "svix.get_application", Credentials: svixTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "svix.create_message", Credentials: svixTestCredentials, Input: map[string]any{"app_id_or_uid": "app_1", "eventType": "e"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "svix.list_applications", Credentials: svixTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sk_test_svixsecret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "svix.unknown", Credentials: svixTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
