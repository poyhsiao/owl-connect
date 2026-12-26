package marketing

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const harmonicAITestCredentials = `{"apiKey":"hm_secret"}`

func newHarmonicAITestExecutor(t *testing.T, handler http.HandlerFunc) *harmonicAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHarmonicAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHarmonicAIActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newHarmonicAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("apikey") != "hm_secret" {
			t.Errorf("apikey = %q", r.Header.Get("apikey"))
		}
		if r.URL.Path == "/companies" && r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"entity_urn":"urn:harmonic:company:1"}`)
			return
		}
		_, _ = io.WriteString(w, `[{"status":"ready"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harmonic_ai.enrich_company", Credentials: harmonicAITestCredentials,
		Input: map[string]any{"name": "Acme", "domain": "acme.com"},
	})
	if err != nil || out.(map[string]any)["entity"].(map[string]any)["entity_urn"] != "urn:harmonic:company:1" {
		t.Fatalf("enrich_company = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harmonic_ai.get_enrichment_status", Credentials: harmonicAITestCredentials,
		Input: map[string]any{"urns": []any{"urn:1", "urn:2"}},
	})
	if err != nil || len(out.(map[string]any)["statuses"].([]any)) != 1 {
		t.Fatalf("get_enrichment_status = %#v, %v", out, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harmonic_ai.get_company_employees", Credentials: harmonicAITestCredentials,
		Input: map[string]any{"id_or_urn": "acme", "size": 5},
	})
	if err != nil {
		t.Fatalf("get_company_employees: %v", err)
	}
	if len(seen) != 3 || !strings.Contains(seen[0], "name=Acme") ||
		!strings.Contains(seen[1], "urns=urn%3A1&urns=urn%3A2") || !strings.Contains(seen[2], "size=5") {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHarmonicAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHarmonicAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied hm_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harmonic_ai.get_company", Credentials: harmonicAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "harmonic_ai.get_enrichment_status", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harmonic_ai.get_enrichment_status", Credentials: harmonicAITestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hm_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "harmonic_ai.unknown", Credentials: harmonicAITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
