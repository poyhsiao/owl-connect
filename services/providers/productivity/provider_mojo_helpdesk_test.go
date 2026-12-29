package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mojoHelpdeskTestCredentials = `{"apiKey":"mojo-secret"}`

func newMojoHelpdeskTestExecutor(t *testing.T, handler http.HandlerFunc) *mojoHelpdeskExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMojoHelpdeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMojoHelpdeskActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantBody             map[string]any
		wantQuery            string
	}{
		{"mojo_helpdesk.list_tickets", http.MethodGet, "/tickets", map[string]any{"page": 2, "perPage": 5}, nil, "page=2"},
		{"mojo_helpdesk.search_tickets", http.MethodGet, "/tickets/search", map[string]any{"query": "login", "reverse": true}, nil, "query=login"},
		{"mojo_helpdesk.get_ticket", http.MethodGet, "/tickets/42", map[string]any{"ticketId": 42}, nil, ""},
		{"mojo_helpdesk.create_ticket", http.MethodPost, "/tickets", map[string]any{"title": "Broken", "ticketQueueId": 3, "customFields": map[string]any{"region": "tw"}}, map[string]any{"title": "Broken", "ticket_queue_id": float64(3), "custom_field_region": "tw"}, ""},
		{"mojo_helpdesk.update_ticket", http.MethodPut, "/tickets/42", map[string]any{"ticketId": 42, "statusId": 7}, map[string]any{"status_id": float64(7)}, ""},
		{"mojo_helpdesk.list_comments", http.MethodGet, "/tickets/42/comments", map[string]any{"ticketId": 42}, nil, ""},
		{"mojo_helpdesk.create_comment", http.MethodPost, "/tickets/42/comments", map[string]any{"ticketId": 42, "body": "Hi"}, map[string]any{"body": "Hi"}, ""},
		{"mojo_helpdesk.list_ticket_queues", http.MethodGet, "/ticket_queues", map[string]any{}, nil, ""},
		{"mojo_helpdesk.list_tags", http.MethodGet, "/tags", map[string]any{"sortBy": "name"}, nil, "sort_by=name"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth, gotQuery string
			var gotBody map[string]any
			executor := newMojoHelpdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-api-key"), r.URL.RawQuery
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mojoHelpdeskTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "mojo-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if gotQuery != "" && !strings.Contains(gotQuery, tc.wantQuery) {
				t.Errorf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			for key, value := range tc.wantBody {
				if gotBody[key] != value {
					t.Errorf("body[%q] = %#v, want %#v", key, gotBody[key], value)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestMojoHelpdeskValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMojoHelpdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"bad mojo-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mojo_helpdesk.get_ticket", Input: map[string]any{"ticketId": "42"}, Credentials: mojoHelpdeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mojo_helpdesk.create_ticket", Input: map[string]any{}, Credentials: mojoHelpdeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mojo_helpdesk.list_tickets", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mojo_helpdesk.unknown", Credentials: mojoHelpdeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mojo_helpdesk.list_tickets", Credentials: mojoHelpdeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mojo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
