package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func liveagentTestExecutor(t *testing.T, handler http.HandlerFunc) *liveagentExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLiveagentExecutor()
	executor.client, executor.apiBaseURL = server.Client(), server.URL+"/api/v3"
	executor.AllowPrivateNetwork = true

	return executor
}

func TestLiveagentExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := liveagentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("apikey") != "secret" {
			t.Errorf("apikey = %q", r.Header.Get("apikey"))
		}
		switch {
		case r.URL.Path == "/api/v3/tickets" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"rows":[{"conversationid":"t1","subject":"Help","owner_email":"a@b.co"}]}`)
		case r.URL.Path == "/api/v3/tickets" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"t2","subject":"Help","tags":"a,b"}`)
		case r.URL.Path == "/api/v3/tickets/t1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"t1","subject":"Help"}`)
		case r.URL.Path == "/api/v3/tickets/t1" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"id":"t1","status":"P"}`)
		case r.URL.Path == "/api/v3/contacts" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"id":"c1","firstname":"A"}]`)
		case r.URL.Path == "/api/v3/contacts" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"c2","firstname":"B"}`)
		case r.URL.Path == "/api/v3/contacts/c1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"c1","firstname":"A"}`)
		case r.URL.Path == "/api/v3/contacts/c1" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"id":"c1","firstname":"C"}`)
		case r.URL.Path == "/api/v3/groups":
			_, _ = io.WriteString(w, `[{"id":"g1","name":"Support"}]`)
		case r.URL.Path == "/api/v3/groups/g1":
			_, _ = io.WriteString(w, `[{"id":"g1","name":"Support"}]`)
		case r.URL.Path == "/api/v3/departments":
			_, _ = io.WriteString(w, `[{"department_id":"d1","name":"Sales"}]`)
		case r.URL.Path == "/api/v3/departments/d1":
			_, _ = io.WriteString(w, `{"department_id":"d1","name":"Sales"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"liveagent.list_tickets", map[string]any{"page": 1, "perPage": 20, "sortDir": "ASC"}},
		{"liveagent.get_ticket", map[string]any{"ticketId": "t1"}},
		{"liveagent.create_ticket", map[string]any{"useridentifier": "a@b.co", "subject": "Help", "departmentid": "1", "recipient": "a@b.co", "message": "hi"}},
		{"liveagent.update_ticket", map[string]any{"ticketId": "t1", "status": "P"}},
		{"liveagent.list_contacts", map[string]any{"page": 1}},
		{"liveagent.get_contact", map[string]any{"contactId": "c1"}},
		{"liveagent.create_contact", map[string]any{"firstname": "B", "emails": []any{"b@b.co"}}},
		{"liveagent.update_contact", map[string]any{"contactId": "c1", "firstname": "C"}},
		{"liveagent.list_groups", nil},
		{"liveagent.get_group", map[string]any{"groupId": "g1"}},
		{"liveagent.list_departments", map[string]any{"sortDir": "DESC"}},
		{"liveagent.get_department", map[string]any{"departmentId": "d1"}},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret","baseUrl":"https://demo.ladesk.com"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	want := "GET /api/v3/tickets?_page=1&_perPage=20&_sortDir=ASC,GET /api/v3/tickets/t1,POST /api/v3/tickets,PUT /api/v3/tickets/t1,GET /api/v3/contacts?_page=1,GET /api/v3/contacts/c1,POST /api/v3/contacts,PUT /api/v3/contacts/c1,GET /api/v3/groups,GET /api/v3/groups/g1,GET /api/v3/departments?_sortDir=DESC,GET /api/v3/departments/d1"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v, want %s", calls, want)
	}
}

func TestLiveagentExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := liveagentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{
		"", "bad", `{}`, `{"apiKey":"secret"}`, `{"apiKey":"secret","baseUrl":"https://demo.ladesk.com/path"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "liveagent.list_groups", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"liveagent.get_ticket", nil, "invalid_input"},
		{"liveagent.create_ticket", map[string]any{"subject": "Help"}, "invalid_input"},
		{"liveagent.update_ticket", map[string]any{"status": "INVALID"}, "invalid_input"},
		{"liveagent.list_tickets", map[string]any{"sortDir": "SIDEWAYS"}, "invalid_input"},
		{"liveagent.create_contact", map[string]any{"gender": "Z"}, "invalid_input"},
		{"liveagent.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret","baseUrl":"https://demo.ladesk.com"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = liveagentTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"slow down secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "liveagent.list_groups", Credentials: `{"apiKey":"secret","baseUrl":"https://demo.ladesk.com"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
