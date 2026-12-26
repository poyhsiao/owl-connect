package finance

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

const lexofficeTestCredentials = `{"apiKey":"lex-secret"}`

func newLexofficeTestExecutor(t *testing.T, handler http.HandlerFunc) *lexofficeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLexofficeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLexofficeActions(t *testing.T) {
	t.Parallel()

	executor := newLexofficeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer lex-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch {
		case r.URL.Path == "/v1/profile":
			_, _ = io.WriteString(w, `{"organizationId":"org-1","companyName":"Acme"}`)
		case r.URL.Path == "/v1/contacts" && r.Method == http.MethodGet:
			if r.URL.Query().Get("email") != "a@example.com" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"content":[{"id":"c1"}],"totalElements":1}`)
		case r.URL.Path == "/v1/contacts/c1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"c1","name":"Ada"}`)
		case r.URL.Path == "/v1/contacts" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "Ada" {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"id":"new-c"}`)
		case r.URL.Path == "/v1/contacts/c1" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"id":"c1"}`)
		case r.URL.Path == "/v1/articles" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"content":[{"id":"a1"}]}`)
		case r.URL.Path == "/v1/articles/a1":
			_, _ = io.WriteString(w, `{"id":"a1"}`)
		case r.URL.Path == "/v1/articles" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"new-a"}`)
		case r.URL.Path == "/v1/articles/a1" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"id":"a1"}`)
		case r.URL.Path == "/v1/voucherlist":
			if r.URL.Query().Get("voucherType") != "invoice" {
				t.Errorf("query=%v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"content":[{"id":"v1"}]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, action := range []string{
		"lexoffice.get_profile", "lexoffice.list_contacts", "lexoffice.get_contact",
		"lexoffice.create_contact", "lexoffice.update_contact", "lexoffice.list_articles",
		"lexoffice.get_article", "lexoffice.create_article", "lexoffice.update_article",
		"lexoffice.list_voucherlist",
	} {
		input := map[string]any{}
		switch action {
		case "lexoffice.list_contacts":
			input["email"] = "a@example.com"
		case "lexoffice.list_voucherlist":
			input["voucherType"] = "invoice"
		case "lexoffice.get_contact", "lexoffice.update_contact":
			input["id"] = "c1"
		case "lexoffice.get_article", "lexoffice.update_article":
			input["id"] = "a1"
		}
		if strings.Contains(action, "create_") || strings.Contains(action, "update_") {
			input["data"] = map[string]any{"name": "Ada"}
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: lexofficeTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLexofficeValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLexofficeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"lex-secret leaked"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lexoffice.get_contact", Input: map[string]any{}, Credentials: lexofficeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lexoffice.create_contact", Input: map[string]any{"id": "c1"}, Credentials: lexofficeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lexoffice.get_profile", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lexoffice.get_profile", Credentials: lexofficeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lex-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}
}
