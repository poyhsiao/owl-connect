package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ticketSourceTestCredentials = `{"apiKey":"ticketsource-secret"}`

func newTicketSourceTestExecutor(t *testing.T, handler http.HandlerFunc) *ticketSourceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTicketSourceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTicketSourceActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "ticket_source.list_events", input: map[string]any{"page": float64(2), "perPage": float64(10)}, wantPath: "/events", wantQuery: map[string]string{"page": "2", "per_page": "10"}},
		{action: "ticket_source.get_event", input: map[string]any{"eventId": "ev1"}, wantPath: "/events/ev1"},
		{action: "ticket_source.list_event_venues", input: map[string]any{"eventId": "ev1"}, wantPath: "/events/ev1/venues"},
		{action: "ticket_source.list_event_dates", input: map[string]any{"eventId": "ev1"}, wantPath: "/events/ev1/dates"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTicketSourceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer ticketsource-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"1","type":"event","attributes":{"name":"Show"},"links":{}}],"links":{},"meta":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ticketSourceTestCredentials, Input: tc.input,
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

func TestTicketSourceValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTicketSourceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"ticketsource-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_source.list_events", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_source.get_event", Credentials: ticketSourceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_source.list_events", Credentials: ticketSourceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ticketsource-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_source.unknown", Credentials: ticketSourceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
