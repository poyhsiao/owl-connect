package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const oncehubTestCredentials = `{"apiKey":"oncehub-secret"}`

func newOncehubTestExecutor(t *testing.T, handler http.HandlerFunc) *oncehubExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOnceHubExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOnceHubActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"oncehub.list_booking_pages", map[string]any{"limit": 5, "expand": []any{"owner"}}, "/v2/booking-pages", "expand=owner&limit=5"},
		{"oncehub.list_event_types", map[string]any{"limit": 10}, "/v2/event-types", "limit=10"},
		{"oncehub.list_bookings", map[string]any{"lastUpdatedTimeGt": "2026-01-01"}, "/v2/bookings", "last_updated_time.gt=2026-01-01"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOncehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("API-Key") != "oncehub-secret" {
					t.Errorf("API-Key = %q", r.Header.Get("API-Key"))
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Link", `<https://api.oncehub.com/v2/bookings?after=cur2>; rel="next"`)
				w.Header().Set("Request-Id", "req1")
				_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"b1"}],"has_more":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: oncehubTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			body := result.(map[string]any)
			if body["nextCursor"] != "cur2" || body["requestId"] != "req1" || body["hasMore"] != true {
				t.Fatalf("result = %#v", body)
			}
		})
	}
}

func TestOnceHubValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOncehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"authentication_error","message":"oncehub-secret denied"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"oncehub.list_bookings", map[string]any{"after": "a", "before": "b"}},
		{"oncehub.list_bookings", map[string]any{"limit": 0}},
		{"oncehub.list_bookings", map[string]any{"limit": 101}},
		{"oncehub.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: oncehubTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "oncehub.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "oncehub.list_bookings",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "oncehub.list_bookings",
		Credentials: oncehubTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "oncehub-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
