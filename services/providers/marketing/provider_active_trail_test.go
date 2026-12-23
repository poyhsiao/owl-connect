package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func activeTrailTestExecutor(t *testing.T, handler http.HandlerFunc) *activeTrailExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewActiveTrailExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func activeTrailExecute(executor *activeTrailExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestActiveTrailExecutorBalance(t *testing.T) {
	t.Parallel()
	executor := activeTrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account/balance" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("authorization") != "token-1" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		_, _ = io.WriteString(w, `{"email":{"credits":10,"percent":50},"sms":{"credits":2},"coupons":{"available":1}}`)
	})

	out, err := activeTrailExecute(executor, "active_trail.get_account_balance", nil, `{"apiKey":"token-1"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	email, _ := result["email"].(map[string]any)
	if email["credits"] != float64(10) {
		t.Fatalf("result = %#v", result)
	}
	if _, ok := result["data"].(map[string]any); !ok {
		t.Fatalf("data = %#v", result["data"])
	}
}

func TestActiveTrailExecutorListContactsQuery(t *testing.T) {
	t.Parallel()
	executor := activeTrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/contacts" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("CustomerStates") != "ACTIVE" || query.Get("SearchTerm") != "ada" || query.Get("Page") != "2" || query.Get("Limit") != "50" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `[{"id":7,"email":"ada@example.com","is_optined":true},{"id":"8","first_name":"Grace"}]`)
	})

	out, err := activeTrailExecute(executor, "active_trail.list_contacts", map[string]any{
		"customer_state": "ACTIVE",
		"search_term":    "ada",
		"page":           float64(2),
		"limit":          float64(50),
	}, `{"apiKey":"token-1"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	contacts, _ := result["contacts"].([]any)
	if len(contacts) != 2 {
		t.Fatalf("contacts = %#v", contacts)
	}
	first, _ := contacts[0].(map[string]any)
	if first["id"] != 7 || first["email"] != "ada@example.com" || first["is_optined"] != true {
		t.Fatalf("first = %#v", first)
	}
	second, _ := contacts[1].(map[string]any)
	if second["id"] != 8 {
		t.Fatalf("second = %#v", second)
	}
}

func TestActiveTrailExecutorUpdateContactStripsID(t *testing.T) {
	t.Parallel()
	executor := activeTrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/contacts/9" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if _, present := body["id"]; present {
			t.Errorf("body should not contain id: %#v", body)
		}
		if body["first_name"] != "Ada" {
			t.Errorf("body = %#v", body)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	out, err := activeTrailExecute(executor, "active_trail.update_contact", map[string]any{
		"id":         float64(9),
		"first_name": "Ada",
	}, `{"apiKey":"token-1"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	contact, _ := result["contact"].(map[string]any)
	if contact["id"] != 9 || contact["first_name"] != "Ada" {
		t.Fatalf("contact = %#v", contact)
	}
}

func TestActiveTrailExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := activeTrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		actionID string
		input    map[string]any
	}{
		{"active_trail.get_contact", map[string]any{}},
		{"active_trail.get_contact", map[string]any{"id": 0}},
		{"active_trail.create_group", map[string]any{}},
		{"active_trail.update_group", map[string]any{"id": 1}},
		{"active_trail.remove_group_member", map[string]any{"group_id": 1}},
	}
	for _, test := range cases {
		_, err := activeTrailExecute(executor, test.actionID, test.input, `{"apiKey":"token-1"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "active_trail.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestActiveTrailExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad token"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"Message":"bad id"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"invalid json", http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := activeTrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := activeTrailExecute(executor, "active_trail.get_contact", map[string]any{"id": 1}, `{"apiKey":"token-1"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestActiveTrailExecutorMalformedPayload(t *testing.T) {
	t.Parallel()
	executor := activeTrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"contacts":"nope"}`)
	})

	_, err := activeTrailExecute(executor, "active_trail.list_contacts", nil, `{"apiKey":"token-1"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestActiveTrailExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := activeTrailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := activeTrailExecute(executor, "active_trail.get_account_balance", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
