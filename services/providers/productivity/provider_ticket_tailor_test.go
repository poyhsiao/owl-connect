package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ticketTailorTestCredentials = `{"apiKey":"tickettailor-secret"}`

func newTicketTailorTestExecutor(t *testing.T, handler http.HandlerFunc) *ticketTailorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTicketTailorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTicketTailorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "ticket_tailor.list_events", input: map[string]any{"limit": float64(5), "status": "live"}, wantPath: "/v1/events", wantQuery: map[string]string{"limit": "5", "status": "live"}},
		{action: "ticket_tailor.get_event", input: map[string]any{"event_id": "ev1"}, wantPath: "/v1/events/ev1"},
		{action: "ticket_tailor.list_orders", input: map[string]any{"email": "ada@example.com"}, wantPath: "/v1/orders", wantQuery: map[string]string{"email": "ada@example.com"}},
		{action: "ticket_tailor.get_order", input: map[string]any{"order_id": "o1"}, wantPath: "/v1/orders/o1"},
		{action: "ticket_tailor.list_issued_tickets", input: map[string]any{"event_id": "ev1"}, wantPath: "/v1/issued_tickets", wantQuery: map[string]string{"event_id": "ev1"}},
		{action: "ticket_tailor.get_issued_ticket", input: map[string]any{"issued_ticket_id": "t1"}, wantPath: "/v1/issued_tickets/t1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTicketTailorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				user, pass, ok := r.BasicAuth()
				if !ok || user != "tickettailor-secret" || pass != "" {
					t.Errorf("basic auth = %q:%q ok=%v", user, pass, ok)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"1"}]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ticketTailorTestCredentials, Input: tc.input,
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

func TestTicketTailorValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTicketTailorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tickettailor-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_tailor.list_events", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_tailor.get_event", Credentials: ticketTailorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_tailor.list_events", Credentials: ticketTailorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tickettailor-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ticket_tailor.unknown", Credentials: ticketTailorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
