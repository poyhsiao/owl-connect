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

func lushaTestExecutor(t *testing.T, handler http.HandlerFunc) *lushaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLushaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLushaExecutorActions(t *testing.T) {
	t.Parallel()
	var paths []string
	executor := lushaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.Header.Get("api_key") != "secret" {
			t.Errorf("api_key = %q", r.Header.Get("api_key"))
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"lusha.get_account_usage", nil, "GET /v3/account/usage"},
		{"lusha.search_contacts", map[string]any{"contacts": []any{}}, "POST /v3/contacts/search"},
		{"lusha.enrich_contacts", map[string]any{"ids": []any{"a"}}, "POST /v3/contacts/enrich"},
		{"lusha.search_companies", map[string]any{"companies": []any{}}, "POST /v3/companies/search"},
		{"lusha.enrich_companies", map[string]any{"ids": []any{"b"}}, "POST /v3/companies/enrich"},
	}
	for _, test := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if strings.Join(paths, ",") != "GET /v3/account/usage,POST /v3/contacts/search,POST /v3/contacts/enrich,POST /v3/companies/search,POST /v3/companies/enrich" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestLushaExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := lushaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "lusha.get_account_usage", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"lusha.enrich_contacts", nil, "invalid_input"},
		{"lusha.enrich_companies", nil, "invalid_input"},
		{"lusha.search_contacts", nil, "invalid_input"},
		{"lusha.search_companies", nil, "invalid_input"},
		{"lusha.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = lushaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"limit hit for secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "lusha.get_account_usage", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
