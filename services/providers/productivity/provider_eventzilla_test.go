package productivity

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const eventzillaTestCredentials = `{"apiKey":"secret-eventzilla-key"}`

func newEventzillaTestExecutor(t *testing.T, handler http.HandlerFunc) *eventzillaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEventzillaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEventzillaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  url.Values
	}{
		{"eventzilla.list_events", map[string]any{"limit": float64(2)}, "/events", url.Values{"limit": {"2"}}},
		{"eventzilla.get_event", map[string]any{"eventid": float64(42)}, "/events/42", nil},
		{"eventzilla.list_event_tickets", map[string]any{"eventid": float64(42)}, "/events/42/tickets", nil},
		{"eventzilla.list_event_transactions", map[string]any{"eventid": float64(42), "offset": float64(1)}, "/events/42/transactions", url.Values{"offset": {"1"}}},
		{"eventzilla.list_event_attendees", map[string]any{"eventid": float64(42)}, "/events/42/attendees", nil},
		{"eventzilla.list_users", map[string]any{"limit": float64(3)}, "/users/", url.Values{"limit": {"3"}}},
		{"eventzilla.get_user", map[string]any{"userid": float64(7)}, "/users/7", nil},
		{"eventzilla.get_transaction", map[string]any{"refno": "REF-1"}, "/transactions/REF-1", nil},
		{"eventzilla.get_attendee", map[string]any{"attendeeid": float64(9)}, "/attendees/9", nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath string
			var gotQuery url.Values
			var gotKey string
			executor := newEventzillaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery, gotKey = r.URL.Path, r.URL.Query(), r.Header.Get("x-api-key")
				_, _ = io.WriteString(w, `{"events":[{"id":42}],"tickets":[],"transactions":[],"attendees":[],"users":[],"transaction":[],"pagination":{}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: eventzillaTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotKey != "secret-eventzilla-key" {
				t.Errorf("request = %s auth=%q, want %s", gotPath, gotKey, tc.path)
			}
			for key, want := range tc.query {
				if gotQuery.Get(key) != want[0] {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestEventzillaValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEventzillaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventzilla.get_event", Input: map[string]any{"eventid": float64(-1)}, Credentials: eventzillaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventzilla.get_transaction", Input: map[string]any{"refno": "R", "checkout_id": float64(1)}, Credentials: eventzillaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventzilla.list_events", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventzilla.unknown", Credentials: eventzillaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newEventzillaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"invalid secret-eventzilla-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eventzilla.list_events", Credentials: eventzillaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-eventzilla-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
