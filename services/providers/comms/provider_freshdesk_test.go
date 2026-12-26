package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func freshdeskTestExecutor(t *testing.T, handler http.HandlerFunc) *freshdeskExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFreshdeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.overrideBaseURL = true

	return executor
}

func freshdeskExecute(executor *freshdeskExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFreshdeskGetAccount(t *testing.T) {
	t.Parallel()
	var path, authorization string
	executor := freshdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"account_id":7,"account_name":"Acme"}`)
	})

	out, err := freshdeskExecute(executor, "freshdesk.get_account", nil, `{"apiKey":"secret","domain":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/api/v2/account" || authorization != providers.RESTBasicAuth("secret", ":X") {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if out.(map[string]any)["account"].(map[string]any)["account_name"] != "Acme" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshdeskListTickets(t *testing.T) {
	t.Parallel()
	var query map[string][]string
	executor := freshdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/tickets" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query = r.URL.Query()
		_, _ = io.WriteString(w, `[{"id":1},{"id":2},{"id":3}]`)
	})

	out, err := freshdeskExecute(executor, "freshdesk.list_tickets", map[string]any{
		"filter":  "open",
		"perPage": float64(3),
		"include": []any{"requester", "company"},
	}, `{"apiKey":"secret","domain":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if query["filter"][0] != "open" || query["per_page"][0] != "3" || query["page"][0] != "1" ||
		query["include"][0] != "requester,company" {
		t.Fatalf("query = %#v", query)
	}
	if out.(map[string]any)["hasMore"] != true || out.(map[string]any)["nextPage"] != 2 {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshdeskGetTicket(t *testing.T) {
	t.Parallel()
	var path string
	executor := freshdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = io.WriteString(w, `{"id":12,"subject":"Help"}`)
	})

	out, err := freshdeskExecute(executor, "freshdesk.get_ticket", map[string]any{"ticketId": float64(12)}, `{"apiKey":"secret","domain":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/api/v2/tickets/12" {
		t.Fatalf("path = %s", path)
	}
	if out.(map[string]any)["ticket"].(map[string]any)["subject"] != "Help" {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshdeskValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := freshdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"freshdesk.get_ticket", map[string]any{"ticketId": "not-a-number"}},
		{"freshdesk.list_ticket_conversations", map[string]any{"ticketId": float64(0)}},
		{"freshdesk.list_tickets", map[string]any{"filter": "open", "email": "a@b.co"}},
	} {
		_, err := freshdeskExecute(executor, test.action, test.input, `{"apiKey":"secret","domain":"acme"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := freshdeskExecute(executor, "freshdesk.unknown", nil, `{"apiKey":"secret","domain":"acme"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, credentials := range []string{`{}`, `{"apiKey":"secret"}`, `{"apiKey":"secret","domain":"bad domain"}`} {
		_, err := freshdeskExecute(executor, "freshdesk.get_account", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusNotFound, `{"message":"missing ticket"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := freshdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := freshdeskExecute(executor, "freshdesk.get_ticket", map[string]any{"ticketId": float64(1)}, `{"apiKey":"secret","domain":"acme"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
