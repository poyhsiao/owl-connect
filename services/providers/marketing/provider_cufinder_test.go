package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cufinderTestExecutor(t *testing.T, handler http.HandlerFunc) *cufinderExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCufinderExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cufinderExecute(executor *cufinderExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCufinderExecutorActions(t *testing.T) {
	t.Parallel()
	var requests []string
	var apiKey, body string
	executor := cufinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		apiKey = r.Header.Get("X-API-Key")
		requests = append(requests, r.Method+" "+r.URL.Path)
		_, _ = io.WriteString(w, `{"success":true,"data":{"domain":"acme.com","name":"Acme","company":{},"person":{}},"meta":{"credits":10}}`)
	})
	credentials := `{"apiKey":"secret"}`

	out, err := cufinderExecute(executor, "cufinder.find_company_domain", map[string]any{
		"name": "Acme", "countryCode": "us", "address": "Main St",
	}, credentials)
	if err != nil {
		t.Fatalf("domain: %v", err)
	}
	if body != `{"address":"Main St","country_code":"US","name":"Acme"}` {
		t.Fatalf("body = %s", body)
	}
	if out.(map[string]any)["domain"] != "acme.com" || out.(map[string]any)["meta"].(map[string]any)["credits"] != float64(10) {
		t.Fatalf("output = %#v", out)
	}
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"cufinder.find_company_name", map[string]any{"domain": "acme.com"}},
		{"cufinder.enrich_company", map[string]any{"query": "Acme"}},
		{"cufinder.enrich_person", map[string]any{"fullName": "Ada Lovelace", "company": "Acme"}},
		{"cufinder.enrich_person_by_email", map[string]any{"email": "ada@acme.com"}},
	} {
		if _, err := cufinderExecute(executor, c.action, c.input, credentials); err != nil {
			t.Fatalf("%s: %v", c.action, err)
		}
	}
	if apiKey != "secret" {
		t.Fatalf("apiKey = %q", apiKey)
	}
	want := "POST /companies/name-to-domain,POST /companies/domain-to-name,POST /companies/enrich,POST /people/enrich-by-name,POST /people/enrich-by-email"
	if strings.Join(requests, ",") != want {
		t.Fatalf("requests = %q", strings.Join(requests, ","))
	}
}

func TestCufinderExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cufinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"cufinder.find_company_domain", map[string]any{}},
		{"cufinder.find_company_domain", map[string]any{"name": ""}},
		{"cufinder.unknown", nil},
	} {
		_, err := cufinderExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "cufinder.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCufinderExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cufinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := cufinderExecute(executor, "cufinder.enrich_company", map[string]any{"query": "Acme"}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCufinderExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"success":false,"error":{"code":"rate_limited","message":"slow secret"}}`, "rate_limited"},
		{http.StatusUnauthorized, `{"success":false,"error":{"code":"unauthorized","message":"bad secret"}}`, "provider_error"},
		{http.StatusBadRequest, `{"success":false,"error":{"code":"validation_failed","message":"invalid"}}`, "invalid_input"},
		{http.StatusInternalServerError, `not json`, "provider_error"},
		{http.StatusOK, `{"success":false,"error":{"code":"unknown","message":"failed"}}`, "provider_error"},
	} {
		executor := cufinderTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := cufinderExecute(executor, "cufinder.enrich_company", map[string]any{"query": "Acme"}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
