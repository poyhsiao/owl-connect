package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pretixTestCredentials = `{"apiKey":"pretix-secret"}`

func newPretixTestExecutor(t *testing.T, handler http.HandlerFunc) *pretixExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPretixExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPretixActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"pretix.list_organizers", map[string]any{"page": 2, "ordering": "name"}, "/api/v1/organizers/", "ordering=name&page=2"},
		{"pretix.get_organizer", map[string]any{"organizer": "org/1"}, "/api/v1/organizers/org%2F1/", ""},
		{"pretix.list_events", map[string]any{"organizer": "org1"}, "/api/v1/organizers/org1/events/", ""},
		{"pretix.get_event", map[string]any{"organizer": "org1", "event": "ev1"}, "/api/v1/organizers/org1/events/ev1/", ""},
		{"pretix.list_items", map[string]any{"organizer": "org1", "event": "ev1"}, "/api/v1/organizers/org1/events/ev1/items/", ""},
		{"pretix.get_item", map[string]any{"organizer": "org1", "event": "ev1", "itemId": 7}, "/api/v1/organizers/org1/events/ev1/items/7/", ""},
		{"pretix.list_orders", map[string]any{"organizer": "org1", "event": "ev1", "status": "p", "search": "a"}, "/api/v1/organizers/org1/events/ev1/orders/", "search=a&status=p"},
		{"pretix.get_order", map[string]any{"organizer": "org1", "event": "ev1", "orderCode": "ABC"}, "/api/v1/organizers/org1/events/ev1/orders/ABC/", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPretixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "Token pretix-secret" {
					t.Error("missing Token auth")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"count":1,"next":null,"previous":null,"results":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: pretixTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestPretixValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPretixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"pretix-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"pretix.list_events", map[string]any{}},
		{"pretix.list_items", map[string]any{"organizer": "org1"}},
		{"pretix.get_order", map[string]any{"organizer": "org1", "event": "ev1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: pretixTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pretix.list_organizers", Credentials: `{"apiKey":"pretix-secret","baseUrl":"http://insecure.example.com"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pretix.list_organizers", Credentials: pretixTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pretix-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pretix.unknown", Credentials: pretixTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newPretixTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pretix.list_organizers", Credentials: pretixTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
