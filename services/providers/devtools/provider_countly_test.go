package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const countlyTestCredentials = `{"apiKey":"countly-secret","baseUrl":"https://countly.example.com"}`

func newCountlyTestExecutor(t *testing.T, handler http.HandlerFunc) *countlyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCountlyExecutor()
	executor.client, executor.baseURL, executor.allowPrivate = server.Client(), server.URL, true

	return executor
}

func TestCountlyActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newCountlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.URL.Query().Get("api_key") != "countly-secret" {
			t.Errorf("query = %v", r.URL.Query())
		}
		switch r.URL.Path {
		case "/o/users/me":
			_, _ = io.WriteString(w, `{"_id":"u1"}`)
		case "/o/apps/mine":
			_, _ = io.WriteString(w, `{"admin_of":{"a1":{}},"user_of":{}}`)
		case "/o/apps/details", "/o/analytics/dashboard":
			_, _ = io.WriteString(w, `{"app_id":"a1"}`)
		case "/o/analytics/sessions":
			_, _ = io.WriteString(w, `[{"sessions":1}]`)
		case "/o/analytics/events":
			if r.URL.Query().Get("event") != "login" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `[{"event":"login"}]`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"countly.get_current_user", nil, "user"},
		{"countly.list_apps", nil, "adminOf"},
		{"countly.get_app_details", map[string]any{"appId": "a1"}, "details"},
		{"countly.get_dashboard_analytics", map[string]any{"appId": "a1"}, "analytics"},
		{"countly.list_session_analytics", map[string]any{"appId": "a1"}, "sessions"},
		{"countly.list_event_analytics", map[string]any{"appId": "a1", "event": "login"}, "events"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: countlyTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(seen) != 6 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestCountlyValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newCountlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"countly-secret failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"countly.get_app_details", nil, countlyTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"countly.list_event_analytics", map[string]any{"appId": "a1"}, countlyTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"countly.get_current_user", nil, `{"apiKey":"countly-secret"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"countly.get_current_user", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	blocked := NewCountlyExecutor()
	_, err := blocked.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "countly.get_current_user", Credentials: countlyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "countly.get_current_user", Credentials: countlyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "countly-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
