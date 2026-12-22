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

func aLeadsTestExecutor(t *testing.T, handler http.HandlerFunc) *aLeadsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewALeadsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func aLeadsExecute(executor *aLeadsExecutor, actionID string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    actionID,
		Input:       input,
		Credentials: credentials,
	})
}

func TestALeadsExecutorFindEmail(t *testing.T) {
	t.Parallel()
	executor := aLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/find-email" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "secret" {
			t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		data, _ := body["data"].(map[string]any)
		if data["document_id"] != "doc-1" || data["first_name"] != "Ada" {
			t.Errorf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"message":{"status":"success","statusCode":200,"description":"ok"},"data":{"response":{"email":"ada@example.com","quality":"valid"}}}`)
	})

	out, err := aLeadsExecute(executor, "a_leads.find_email", map[string]any{
		"document_id": "doc-1",
		"first_name":  "  Ada  ",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	message, _ := result["message"].(map[string]any)
	response, _ := result["response"].(map[string]any)
	if message["statusCode"] != float64(200) || response["email"] != "ada@example.com" {
		t.Fatalf("result = %#v", result)
	}
	if _, ok := result["raw"].(map[string]any); !ok {
		t.Fatalf("raw = %#v", result["raw"])
	}
}

func TestALeadsExecutorFindPhone(t *testing.T) {
	t.Parallel()
	executor := aLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/find-phone" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"message":{"status":"success"},"data":{"response":{"phone_number":"+1 555 0100"}}}`)
	})

	out, err := aLeadsExecute(executor, "a_leads.find_phone", map[string]any{"linkedin_username": "ada"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["phone_number"] != "+1 555 0100" {
		t.Fatalf("result = %#v", result)
	}
}

func TestALeadsExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := aLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		actionID string
		input    map[string]any
	}{
		{"a_leads.find_email", map[string]any{}},
		{"a_leads.find_email", map[string]any{"first_name": "Ada", "last_name": "L"}},
		{"a_leads.find_personal_email", map[string]any{}},
		{"a_leads.find_phone", map[string]any{"linkedin_username": "  "}},
		{"a_leads.verify_email", map[string]any{}},
	}
	for _, test := range cases {
		_, err := aLeadsExecute(executor, test.actionID, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "a_leads.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestALeadsExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":{"description":"slow down"}}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad input"}`, "invalid_input"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
		{"invalid json", http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := aLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := aLeadsExecute(executor, "a_leads.verify_email", map[string]any{"email": "ada@example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestALeadsExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := aLeadsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := aLeadsExecute(executor, "a_leads.verify_email", map[string]any{"email": "ada@example.com"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
