package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const supportbeeTestCredentials = `{"apiKey":"bee-secret","values":{"company":"acme"}}`

func newSupportbeeTestExecutor(t *testing.T, handler http.HandlerFunc) *supportbeeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &supportbeeExecutor{client: server.Client(), baseURL: server.URL}
}

func TestSupportbeeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
		wantKey    string
	}{
		{action: "supportbee.list_tickets", input: map[string]any{"page": 2}, wantMethod: http.MethodGet, wantPath: "/tickets", wantQuery: "page=2", wantKey: "tickets"},
		{action: "supportbee.search_tickets", input: map[string]any{"query": "hello"}, wantMethod: http.MethodGet, wantPath: "/tickets/search", wantQuery: "query=hello", wantKey: "tickets"},
		{action: "supportbee.get_ticket", input: map[string]any{"id": "5"}, wantMethod: http.MethodGet, wantPath: "/tickets/5", wantKey: "ticket"},
		{action: "supportbee.create_ticket", input: map[string]any{"subject": "Help", "text": "Details"}, wantMethod: http.MethodPost, wantPath: "/tickets", wantKey: "ticket"},
		{action: "supportbee.list_ticket_replies", input: map[string]any{"ticket_id": "5"}, wantMethod: http.MethodGet, wantPath: "/tickets/5/replies", wantKey: "replies"},
		{action: "supportbee.get_ticket_reply", input: map[string]any{"ticket_id": "5", "reply_id": "2"}, wantMethod: http.MethodGet, wantPath: "/tickets/5/replies/2", wantKey: "reply"},
		{action: "supportbee.create_ticket_reply", input: map[string]any{"ticket_id": "5", "text": "Reply"}, wantMethod: http.MethodPost, wantPath: "/tickets/5/replies", wantKey: "reply"},
		{action: "supportbee.list_ticket_comments", input: map[string]any{"ticket_id": "5"}, wantMethod: http.MethodGet, wantPath: "/tickets/5/comments", wantKey: "comments"},
		{action: "supportbee.create_ticket_comment", input: map[string]any{"ticket_id": "5", "text": "Note"}, wantMethod: http.MethodPost, wantPath: "/tickets/5/comments", wantKey: "comment"},
		{action: "supportbee.list_labels", wantMethod: http.MethodGet, wantPath: "/labels", wantKey: "labels"},
		{action: "supportbee.add_label_to_ticket", input: map[string]any{"ticket_id": "5", "label_name": "Urgent"}, wantMethod: http.MethodPost, wantPath: "/tickets/5/labels/Urgent", wantKey: "label"},
		{action: "supportbee.remove_label_from_ticket", input: map[string]any{"ticket_id": "5", "label_name": "Urgent"}, wantMethod: http.MethodDelete, wantPath: "/tickets/5/labels/Urgent", wantKey: "ok"},
		{action: "supportbee.list_users", input: map[string]any{"with_invited": true}, wantMethod: http.MethodGet, wantPath: "/users", wantQuery: "with_invited=true", wantKey: "users"},
		{action: "supportbee.get_user", input: map[string]any{"id": "3"}, wantMethod: http.MethodGet, wantPath: "/users/3", wantKey: "user"},
		{action: "supportbee.create_user", input: map[string]any{"name": "Ada", "email": "ada@example.com"}, wantMethod: http.MethodPost, wantPath: "/users", wantKey: "user"},
		{action: "supportbee.update_user", input: map[string]any{"id": "3", "name": "Ada 2", "email": "ada@example.com"}, wantMethod: http.MethodPut, wantPath: "/users/3", wantKey: "user"},
		{action: "supportbee.list_teams", input: map[string]any{"with_users": true}, wantMethod: http.MethodGet, wantPath: "/teams", wantQuery: "with_users=true", wantKey: "teams"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer bee-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantKey == "ok" {
					_, _ = w.Write([]byte(`{}`))
					return
				}
				if tc.wantKey == "ticket" || tc.wantKey == "tickets" {
					wrapper := tc.wantKey
					if tc.wantKey == "tickets" {
						wrapper = "tickets"
					}
					_, _ = w.Write([]byte(`{"` + wrapper + `":[{"id":1,"subject":"Hi"}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":1,"name":"Acme"}`))
			})
			executor := NewSupportbeeExecutor()
			executor.client, executor.baseURL = server.Client(), server.URL
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: supportbeeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if record, ok := out.(map[string]any); !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %s", out, tc.wantKey)
			}
		})
	}
}

func TestSupportbeeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSupportbeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bee-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supportbee.list_tickets", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supportbee.list_tickets", Credentials: `{"apiKey":"bee-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supportbee.create_ticket", Credentials: supportbeeTestCredentials, Input: map[string]any{"subject": "Hi"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supportbee.list_tickets", Credentials: supportbeeTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "bee-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supportbee.unknown", Credentials: supportbeeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSupportbeeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supportbee.list_tickets", Credentials: supportbeeTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
