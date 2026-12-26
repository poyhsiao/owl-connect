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

const companyenrichTestCredentials = `{"apiKey":"cenrich_secret"}`

func newCompanyenrichTestExecutor(t *testing.T, handler http.HandlerFunc) *CompanyenrichExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCompanyenrichExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCompanyenrichActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, uri, auth string
		body              map[string]any
	}
	var calls []captured
	executor := newCompanyenrichTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), body})
		switch r.URL.Path {
		case "/companies/search/count":
			_, _ = io.WriteString(w, `42`)
		case "/companies/enrich":
			_, _ = io.WriteString(w, `{"name":"Acme"}`)
		default:
			_, _ = io.WriteString(w, `{"items":[{"name":"Acme"}],"page":1,"totalPages":1,"totalItems":1,"metadata":{"scores":{"a":0.9}}}`)
		}
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		uri      string
	}{
		{"companyenrich.get_current_user", nil, http.MethodGet, "/me"},
		{"companyenrich.enrich_company_by_domain", map[string]any{"domain": "acme.com", "expand": []any{"employees"}}, http.MethodGet, "/companies/enrich?domain=acme.com&expand=employees"},
		{"companyenrich.enrich_company_by_properties", map[string]any{"name": "Acme"}, http.MethodPost, "/companies/enrich"},
		{"companyenrich.search_companies", map[string]any{"name": "Acme"}, http.MethodPost, "/companies/search"},
		{"companyenrich.count_companies", map[string]any{"name": "Acme"}, http.MethodPost, "/companies/search/count"},
		{"companyenrich.find_similar_companies", map[string]any{"name": "Acme"}, http.MethodPost, "/companies/similar"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: companyenrichTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out == nil {
			t.Fatalf("%s returned nil", tc.actionID)
		}
	}
	if len(calls) != len(cases) {
		t.Fatalf("calls = %d, want %d", len(calls), len(cases))
	}
	for i, tc := range cases {
		if calls[i].method != tc.method || calls[i].uri != tc.uri || calls[i].auth != "Bearer cenrich_secret" {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[i].method, calls[i].uri, calls[i].auth)
		}
	}
	if calls[2].body["expand"] != nil || calls[2].body["name"] != "Acme" {
		t.Fatalf("enrich body = %#v", calls[2].body)
	}
}

func TestCompanyenrichErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCompanyenrichTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/me":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"detail":"bad cenrich_secret"}`)
		case "/companies/search/count":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"detail":"slow down"}`)
		default:
			_, _ = io.WriteString(w, `{"name":"Acme"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "companyenrich.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "companyenrich.enrich_company_by_properties", Input: map[string]any{}, Credentials: companyenrichTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "companyenrich.get_current_user", Credentials: companyenrichTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cenrich_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "companyenrich.count_companies", Input: map[string]any{}, Credentials: companyenrichTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
