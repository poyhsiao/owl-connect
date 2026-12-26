package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const nylasTestCredentials = `{"apiKey":"nylas-secret"}`

func newNylasTestExecutor(t *testing.T, handler http.HandlerFunc) *nylasExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNylasExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNylasActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		key    string
	}{
		{"nylas.list_grants", map[string]any{"limit": 5, "grantStatus": "valid", "email": "a@b.com"}, "/grants", "email=a%40b.com&grant_status=valid&limit=5", "grants"},
		{"nylas.get_grant", map[string]any{"grantId": "g1", "exposeAliases": true}, "/grants/g1", "expose_aliases=true", "grant"},
		{"nylas.list_calendars", map[string]any{"grantId": "g1", "limit": 2}, "/grants/g1/calendars", "limit=2", "calendars"},
		{"nylas.list_events", map[string]any{"grantId": "g1", "calendarId": "c1", "limit": 3, "showCancelled": true}, "/grants/g1/events", "calendar_id=c1&limit=3&show_cancelled=true", "events"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNylasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("authorization") != "Bearer nylas-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.action == "nylas.get_grant" {
					_, _ = w.Write([]byte(`{"request_id":"req1","data":{"id":"g1"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"request_id":"req1","data":[{"id":"d1"}],"limit":5,"offset":0,"next_cursor":"cur"}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: nylasTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			body := result.(map[string]any)
			if body["requestId"] != "req1" || body[tc.key] == nil {
				t.Fatalf("result = %#v", body)
			}
		})
	}
}

func TestNylasValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNylasTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/grants/bad" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"nylas-secret denied"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rate limit"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"nylas.get_grant", nil},
		{"nylas.list_calendars", nil},
		{"nylas.list_events", map[string]any{"grantId": "g1"}},
		{"nylas.list_grants", map[string]any{"grantStatus": "expired"}},
		{"nylas.list_grants", map[string]any{"limit": 0}},
		{"nylas.list_grants", map[string]any{"since": -1}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: nylasTestCredentials,
			Input:       tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nylas.unknown",
		Credentials: nylasTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nylas.list_grants",
		Credentials: ``,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nylas.get_grant",
		Credentials: nylasTestCredentials,
		Input:       map[string]any{"grantId": "bad"},
	})
	if err == nil || strings.Contains(err.Error(), "nylas-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "nylas.list_grants",
		Credentials: nylasTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
