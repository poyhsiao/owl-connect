package productivity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const helpdeskTestCredentials = `{"apiKey":"hd_secret","accountId":"acct_1"}`

func newHelpdeskTestExecutor(t *testing.T, handler http.HandlerFunc) *helpdeskExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHelpdeskExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHelpdeskTicketActions(t *testing.T) {
	t.Parallel()

	var seen []string
	var body map[string]any
	executor := newHelpdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Basic YWNjdF8xOmhkX3NlY3JldA==" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		if r.Method == http.MethodDelete || (r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/silo")) {
			_, _ = io.WriteString(w, `OK`)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/tickets" {
			_, _ = io.WriteString(w, `[{"ID":"1","subject":"Help"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"ID":"1","subject":"Help"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpdesk.list_tickets", Credentials: helpdeskTestCredentials,
		Input: map[string]any{"status": "open", "teamIds": []any{"t1", "t2"}},
	})
	if err != nil || len(out.(map[string]any)["tickets"].([]any)) != 1 {
		t.Fatalf("list_tickets = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpdesk.create_ticket", Credentials: helpdeskTestCredentials,
		Input: map[string]any{"subject": "Help", "message": map[string]any{"text": "Hi"}},
	})
	if err != nil || out.(map[string]any)["ticket"].(map[string]any)["ID"] != "1" {
		t.Fatalf("create_ticket = %#v, %v", out, err)
	}
	if body["subject"] != "Help" {
		t.Fatalf("body = %#v", body)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpdesk.move_ticket_to_silo", Credentials: helpdeskTestCredentials,
		Input: map[string]any{"ticketId": "1", "silo": "support"},
	})
	if err != nil || out.(map[string]any)["ok"] != true {
		t.Fatalf("move_ticket_to_silo = %#v, %v", out, err)
	}
	if len(seen) != 3 || !strings.Contains(seen[0], "teamIDs%5B%5D=t1%2Ct2") ||
		seen[1] != "POST /v1/tickets" || seen[2] != "PUT /v1/tickets/1/silo" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHelpdeskValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHelpdeskTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad hd_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpdesk.get_ticket", Credentials: helpdeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpdesk.update_ticket", Credentials: helpdeskTestCredentials,
		Input: map[string]any{"ticketId": "1"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":"hd_secret"}`, `{"apiKey":"hd_secret","accountId":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "helpdesk.list_agents", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpdesk.list_agents", Credentials: helpdeskTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hd_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "helpdesk.unknown", Credentials: helpdeskTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
