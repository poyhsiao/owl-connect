package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const indexedCredentials = `{"apiKey":"indexed-secret"}`

func newIndexedTestExecutor(t *testing.T, handler http.HandlerFunc) *indexedExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIndexedExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestIndexedActions(t *testing.T) {
	t.Parallel()
	var gotKey, gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	executor := newIndexedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotMethod, gotPath, gotQuery = r.Header.Get("x-api-key"), r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = nil
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		}
		_, _ = io.WriteString(w, `{"data":{"name":"Acme"}}`)
	})

	byDomain, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "indexed.lookup_company_by_domain", Input: map[string]any{"domain": "acme.com"}, Credentials: indexedCredentials,
	})
	if err != nil || gotKey != "indexed-secret" || gotPath != "/companies" || gotQuery != "domain=acme.com" {
		t.Fatalf("lookup_company_by_domain = %#v, %s %s?%s key=%q, %v", byDomain, gotMethod, gotPath, gotQuery, gotKey, err)
	}
	lookup, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "indexed.lookup_companies_by_domains", Input: map[string]any{"domains": []any{"acme.com"}}, Credentials: indexedCredentials,
	})
	if err != nil || gotMethod != http.MethodPost || gotBody["domains"].([]any)[0] != "acme.com" || lookup.(map[string]any)["data"] == nil {
		t.Fatalf("lookup_companies_by_domains = %#v, %v", lookup, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "indexed.search_companies",
		Input:       map[string]any{"industries": []any{"SaaS", "AI"}, "limit": float64(10), "sort": "name", "order": "asc"},
		Credentials: indexedCredentials,
	})
	if err != nil || gotQuery != "industries=SaaS%2CAI&limit=10&order=asc&sort=name" {
		t.Fatalf("search_companies query = %q, %v", gotQuery, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "indexed.get_company", Input: map[string]any{"slug": "a/b", "depth": "full"}, Credentials: indexedCredentials,
	})
	if err != nil || gotPath != "/companies/a%2Fb" || gotQuery != "depth=full" {
		t.Fatalf("get_company = %s?%s, %v", gotPath, gotQuery, err)
	}
}

func TestIndexedInputValidation(t *testing.T) {
	t.Parallel()
	executor := newIndexedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing domain", "indexed.lookup_company_by_domain", map[string]any{}},
		{"missing domains", "indexed.lookup_companies_by_domains", map[string]any{}},
		{"too many domains", "indexed.lookup_companies_by_domains", map[string]any{"domains": make([]any, 101)}},
		{"missing slug", "indexed.get_company", map[string]any{}},
		{"bad depth", "indexed.get_company", map[string]any{"slug": "acme", "depth": "deep"}},
		{"bad order", "indexed.search_companies", map[string]any{"order": "up"}},
		{"limit too high", "indexed.search_companies", map[string]any{"limit": float64(101)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: indexedCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestIndexedCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	executor := newIndexedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "indexed.lookup_company_by_domain", Input: map[string]any{"domain": "acme.com"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow indexed-secret"}`, "rate_limited", 429},
		{"payment required", http.StatusPaymentRequired, `{"error":"out of credits"}`, "insufficient_credit", 402},
		{"tier upgrade", http.StatusForbidden, `{"error":"upgrade","code":"TIER_UPGRADE_REQUIRED"}`, "invalid_input", 400},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad indexed-secret"}`, "provider_error", 502},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newIndexedTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "indexed.lookup_company_by_domain", Input: map[string]any{"domain": "acme.com"}, Credentials: indexedCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "indexed-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestIndexedUnknownAction(t *testing.T) {
	t.Parallel()
	_, err := NewIndexedExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "indexed.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
