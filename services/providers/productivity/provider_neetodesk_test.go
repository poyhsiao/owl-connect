package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const neetodeskTestCredentials = `{"apiKey":"neetodesk-secret","subdomain":"acme"}`

func newNeetodeskTestExecutor(t *testing.T, handler http.HandlerFunc) *neetodeskExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNeetodeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNeetodeskActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
		output string
	}{
		{"neetodesk.list_tickets", map[string]any{"page_number": 2, "status": "open"}, http.MethodGet, "/tickets", "page_number=2&status=open", nil, `"tickets":[{"id":1}]`},
		{"neetodesk.get_ticket", map[string]any{"ticket_id": "T-1"}, http.MethodGet, "/tickets/T-1", "", nil, `"ticket":{"id":1}`},
		{"neetodesk.create_ticket", map[string]any{"email": "a@b.com", "subject": "hi", "description": "body"}, http.MethodPost, "/tickets", "", map[string]any{"email": "a@b.com", "subject": "hi", "description": "body"}, `"ticket":{"id":2}`},
		{"neetodesk.update_ticket", map[string]any{"ticket_id": "T-1", "status": "closed"}, http.MethodPut, "/tickets/T-1", "", map[string]any{"status": "closed"}, `"ticket":{"id":1}`},
		{"neetodesk.list_comments", map[string]any{"ticket_id": "T-1", "page_size": 10}, http.MethodGet, "/tickets/T-1/comments", "page_size=10", nil, `"comments":[]`},
		{"neetodesk.create_comment", map[string]any{"ticket_id": "T-1", "author_email": "a@b.com", "content": "hello"}, http.MethodPost, "/tickets/T-1/comments", "", map[string]any{"author_email": "a@b.com", "content": "hello"}, `"comment":{"id":3}`},
		{"neetodesk.list_team_members", map[string]any{"email": "a@b.com"}, http.MethodGet, "/team-members", "email=a%40b.com", nil, `"team_members":[]`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNeetodeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("%s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.URL.RawQuery; got != tc.query {
					t.Errorf("query = %q, want %q", got, tc.query)
				}
				if r.Header.Get("X-Api-Key") != "neetodesk-secret" {
					t.Errorf("missing X-Api-Key header")
				}
				if tc.body != nil {
					var got map[string]any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					for k, v := range tc.body {
						if got[k] != v {
							t.Errorf("body[%s] = %#v, want %#v", k, got[k], v)
						}
					}
					if _, ok := got["ticket_id"]; ok {
						t.Errorf("ticket_id leaked into body")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte("{" + tc.output + "}"))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: neetodeskTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream not called")
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v, want object", out)
			}
		})
	}
}

func TestNeetodeskValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNeetodeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad neetodesk-secret"}`))
	})

	for _, action := range []string{"neetodesk.get_ticket", "neetodesk.list_comments", "neetodesk.create_comment", "neetodesk.update_ticket"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{}, Credentials: neetodeskTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetodesk.get_ticket", Input: map[string]any{"ticket_id": "T-1"}, Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetodesk.get_ticket", Input: map[string]any{"ticket_id": "T-1"},
		Credentials: `{"apiKey":"neetodesk-secret","subdomain":"bad_sub"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetodesk.get_ticket", Input: map[string]any{"ticket_id": "T-1"}, Credentials: neetodeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "neetodesk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetodesk.unknown", Credentials: neetodeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	rateLimited := newNeetodeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = rateLimited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neetodesk.list_tickets", Credentials: neetodeskTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
