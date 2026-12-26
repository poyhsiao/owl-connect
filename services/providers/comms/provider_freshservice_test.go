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

func freshserviceTestExecutor(t *testing.T, handler http.HandlerFunc) *freshserviceExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFreshserviceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.overrideBaseURL = true

	return executor
}

func freshserviceExecute(executor *freshserviceExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFreshserviceListTickets(t *testing.T) {
	t.Parallel()
	var path, authorization string
	var query map[string][]string
	executor := freshserviceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, `[{"id":1},{"id":2}]`)
	})

	out, err := freshserviceExecute(executor, "freshservice.list_tickets", map[string]any{
		"perPage": float64(2), "workspaceId": float64(9), "include": []any{"requester"},
	}, `{"apiKey":"secret","domain":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/api/v2/tickets" || authorization != providers.RESTBasicAuth("secret", ":X") {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if query["per_page"][0] != "2" || query["workspace_id"][0] != "9" || query["include"][0] != "requester" {
		t.Fatalf("query = %#v", query)
	}
	if out.(map[string]any)["hasMore"] != true || out.(map[string]any)["nextPage"] != 2 {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshserviceCreateTicket(t *testing.T) {
	t.Parallel()
	var method, path string
	var body []byte
	executor := freshserviceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"id":55}`)
	})

	out, err := freshserviceExecute(executor, "freshservice.create_ticket", map[string]any{
		"subject": "Help", "description": "Broken", "status": float64(2), "priority": float64(1),
		"email": "a@b.co", "tags": []any{"urgent"},
	}, `{"apiKey":"secret","domain":"acme"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/api/v2/tickets" {
		t.Fatalf("request = %s %s", method, path)
	}
	if !strings.Contains(string(body), `"email":"a@b.co"`) || !strings.Contains(string(body), `"tags":["urgent"]`) {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["ticket"].(map[string]any)["id"] != float64(55) {
		t.Fatalf("output = %#v", out)
	}
}

func TestFreshserviceValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := freshserviceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"freshservice.list_tickets", map[string]any{"orderType": "asc"}},
		{"freshservice.get_ticket", nil},
		{"freshservice.create_ticket", map[string]any{"subject": "Help"}},
		{"freshservice.create_service_request", nil},
		{"freshservice.unknown", nil},
	} {
		_, err := freshserviceExecute(executor, test.action, test.input, `{"apiKey":"secret","domain":"acme"}`)
		code := "invalid_input"
		if test.action == "freshservice.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
	for _, credentials := range []string{`{}`, `{"apiKey":"secret"}`} {
		_, err := freshserviceExecute(executor, "freshservice.list_tickets", nil, credentials)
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
		executor := freshserviceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := freshserviceExecute(executor, "freshservice.get_ticket", map[string]any{"ticketId": float64(1)}, `{"apiKey":"secret","domain":"acme"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
