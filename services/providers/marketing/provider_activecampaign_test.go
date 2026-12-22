package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func activecampaignTestExecutor(t *testing.T, handler http.HandlerFunc) (*activecampaignExecutor, string) {
	t.Helper()

	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	executor := NewActivecampaignExecutor()
	executor.client = server.Client()

	return executor, server.URL
}

func activecampaignExecute(executor *activecampaignExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestActivecampaignExecutorGetCurrentUser(t *testing.T) {
	t.Parallel()
	executor, apiURL := activecampaignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/3/users/me" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Api-Token") != "token-1" {
			t.Errorf("Api-Token = %q", r.Header.Get("Api-Token"))
		}
		_, _ = io.WriteString(w, `{"user":{"id":"1","email":"ada@example.com","firstName":"Ada","username":"ada"}}`)
	})

	out, err := activecampaignExecute(executor, "activecampaign.get_current_user", nil, `{"apiKey":"token-1","apiUrl":"`+apiURL+`/api/3/"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	user, _ := result["user"].(map[string]any)
	if user["id"] != "1" || user["email"] != "ada@example.com" || user["firstName"] != "Ada" {
		t.Fatalf("user = %#v", user)
	}
}

func TestActivecampaignExecutorListContacts(t *testing.T) {
	t.Parallel()
	executor, apiURL := activecampaignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/3/contacts" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("limit") != "10" || query.Get("orders[email]") != "DESC" || query.Get("filters[created_after]") != "2026-01-01" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"contacts":[{"id":"5","email":"a@b.co","deleted":"1","fieldValues":[{"field":"f1","value":"v1"}]}],"meta":{"total":"1","page_input":{"limit":"10","offset":"0"}}}`)
	})

	out, err := activecampaignExecute(executor, "activecampaign.list_contacts", map[string]any{
		"limit":         float64(10),
		"sortBy":        "email",
		"sortDirection": "desc",
		"createdAfter":  "2026-01-01",
	}, `{"apiKey":"token-1","apiUrl":"`+apiURL+`"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	contacts, _ := result["contacts"].([]any)
	first, _ := contacts[0].(map[string]any)
	if first["id"] != "5" || first["deleted"] != true {
		t.Fatalf("contact = %#v", first)
	}
	fieldValues, _ := first["fieldValues"].([]any)
	if len(fieldValues) != 1 {
		t.Fatalf("fieldValues = %#v", fieldValues)
	}
	pagination, _ := result["pagination"].(map[string]any)
	if pagination["total"] != 1 || pagination["limit"] != 10 || pagination["offset"] != 0 {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestActivecampaignExecutorUpsertContact(t *testing.T) {
	t.Parallel()
	executor, apiURL := activecampaignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/3/contact/sync" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		contact, _ := body["contact"].(map[string]any)
		if contact["email"] != "a@b.co" || contact["firstName"] != "Ada" {
			t.Errorf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"contact":{"id":"9","email":"a@b.co"}}`)
	})

	_, err := activecampaignExecute(executor, "activecampaign.upsert_contact", map[string]any{
		"email":     "a@b.co",
		"firstName": "Ada",
		"fieldValues": []any{
			map[string]any{"field": "f1", "value": "v1"},
		},
	}, `{"apiKey":"token-1","apiUrl":"`+apiURL+`"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
}

func TestActivecampaignExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor, apiURL := activecampaignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		actionID string
		input    map[string]any
	}{
		{"activecampaign.get_contact", map[string]any{}},
		{"activecampaign.upsert_contact", map[string]any{}},
		{"activecampaign.upsert_contact", map[string]any{"email": "a@b.co", "fieldValues": []any{map[string]any{"field": "f"}}}},
	}
	for _, test := range cases {
		_, err := activecampaignExecute(executor, test.actionID, test.input, `{"apiKey":"token-1","apiUrl":"`+apiURL+`"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "activecampaign.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestActivecampaignExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   int
		body     string
		actionID string
		code     string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "activecampaign.list_fields", "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad token"}`, "activecampaign.list_fields", "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad query"}`, "activecampaign.list_fields", "invalid_input"},
		{"server error", http.StatusInternalServerError, ``, "activecampaign.list_fields", "provider_error"},
		{"missing contact", http.StatusNotFound, `{"message":"not found"}`, "activecampaign.get_contact", "invalid_input"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, apiURL := activecampaignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			input := map[string]any{"contactId": "5"}
			if test.actionID == "activecampaign.list_fields" {
				input = nil
			}
			_, err := activecampaignExecute(executor, test.actionID, input, `{"apiKey":"token-1","apiUrl":"`+apiURL+`"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestActivecampaignExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	executor, apiURL := activecampaignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{
		"",
		"not-json",
		`{"apiKey":"token-1"}`,
		`{"apiKey":"token-1","apiUrl":"ftp://example.com"}`,
		`{"apiUrl":"` + apiURL + `"}`,
	} {
		_, err := activecampaignExecute(executor, "activecampaign.list_fields", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
