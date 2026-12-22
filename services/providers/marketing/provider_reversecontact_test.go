package marketing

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

func TestReversecontactExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var personBody, companyBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v2/enrich/persons":
			_ = json.NewDecoder(r.Body).Decode(&personBody)
			_, _ = io.WriteString(w, `{"person":{"email":"a@example.com"}}`)
		case "/v2/enrich/companies":
			_ = json.NewDecoder(r.Body).Decode(&companyBody)
			_, _ = io.WriteString(w, `{"company":{"domain":"example.com"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewReversecontactExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "reversecontact.enrich_person",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"email": " a@example.com "},
	})
	if err != nil {
		t.Fatalf("enrich_person: %v", err)
	}
	if authorization != "Bearer secret" || personBody["email"] != "a@example.com" {
		t.Fatalf("authorization = %q, body = %#v", authorization, personBody)
	}
	if _, ok := out.(map[string]any)["person"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "reversecontact.enrich_company",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"domain": " example.com "},
	})
	if err != nil || companyBody["domain"] != "example.com" {
		t.Fatalf("enrich_company: %v body = %#v", err, companyBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "reversecontact.enrich_person",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"email": "  "},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reversecontact.enrich_person"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reversecontact.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"no such person"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "reversecontact.enrich_person",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"email": "a@example.com"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestReversecontactMalformedJSON(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "plain text")
	})
	executor := NewReversecontactExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "reversecontact.enrich_company",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"domain": "example.com"},
	})
	if err != nil {
		t.Fatalf("enrich_company: %v", err)
	}
	if !strings.Contains(out.(map[string]any)["message"].(string), "plain text") {
		t.Fatalf("out = %#v", out)
	}
}
