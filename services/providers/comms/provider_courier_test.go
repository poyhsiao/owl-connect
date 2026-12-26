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

const courierTestCredentials = `{"apiKey":"courier-secret"}`

func newCourierTestExecutor(t *testing.T, handler http.HandlerFunc) *courierExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCourierExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCourierActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newCourierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer courier-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.URL.Path == "/send" && r.Method == http.MethodPost:
			if r.Header.Get("idempotency-key") != "idem-1" {
				t.Errorf("idempotency-key = %q", r.Header.Get("idempotency-key"))
			}
			_, _ = io.WriteString(w, `{"requestId":"req-1"}`)
		case r.URL.Path == "/profiles/u1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"profile":{"name":"Ada"},"preferences":{}}`)
		case r.URL.Path == "/profiles/u1" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"status":"success"}`)
		case r.URL.Path == "/profiles/u1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/lists" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"paging":{"cursor":"c1","more":false},"items":[{"id":"l1","name":"News"}]}`)
		case r.URL.Path == "/lists/l1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"l1","name":"News"}`)
		case r.URL.Path == "/lists/l1" && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/lists/l1/subscriptions" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"paging":{},"items":[{"recipientId":"u1"}]}`)
		case r.URL.Path == "/lists/l1/subscriptions" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{}`)
		case r.URL.Path == "/lists/l1/subscriptions/u1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"courier.send_message", map[string]any{"message": map[string]any{"to": map[string]any{"userId": "u1"}}, "idempotencyKey": "idem-1"}, "requestId"},
		{"courier.get_profile", map[string]any{"userId": "u1"}, "profile"},
		{"courier.merge_profile", map[string]any{"userId": "u1", "profile": map[string]any{"name": "Ada"}}, "status"},
		{"courier.delete_profile", map[string]any{"userId": "u1"}, "success"},
		{"courier.list_lists", nil, "lists"},
		{"courier.get_list", map[string]any{"listId": "l1"}, "list"},
		{"courier.upsert_list", map[string]any{"listId": "l1", "name": "News"}, "success"},
		{"courier.delete_list", map[string]any{"listId": "l1"}, "success"},
		{"courier.list_list_subscriptions", map[string]any{"listId": "l1"}, "subscriptions"},
		{"courier.add_list_subscribers", map[string]any{"listId": "l1", "recipients": []any{map[string]any{"recipientId": "u1"}}}, "success"},
		{"courier.unsubscribe_list_subscriber", map[string]any{"listId": "l1", "userId": "u1"}, "success"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: courierTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(seen) != 11 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestCourierValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCourierTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"courier-secret failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"courier.send_message", map[string]any{}, courierTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"courier.get_profile", nil, courierTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"courier.upsert_list", map[string]any{"listId": "l1"}, courierTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"courier.add_list_subscribers", map[string]any{"listId": "l1", "recipients": []any{map[string]any{}}}, courierTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"courier.list_lists", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "courier.list_lists", Credentials: courierTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "courier-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
