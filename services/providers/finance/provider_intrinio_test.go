package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestIntrinioExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var auth string
	executor := NewIntrinioExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path+"?"+r.URL.RawQuery)
		auth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"companies":[],"stock_prices":[],"security":{"id":"s1"},"next_page":"n2"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"intrinio.search_companies", map[string]any{"query": "Apple", "pageSize": float64(10)}},
		{"intrinio.lookup_company", map[string]any{"identifier": "AAPL"}},
		{"intrinio.lookup_security", map[string]any{"identifier": "AAPL"}},
		{"intrinio.get_security_stock_prices", map[string]any{"identifier": "AAPL", "startDate": "2024-01-01"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", test.action)
		}
	}
	if auth != "Bearer secret" || len(calls) != 4 || !strings.Contains(calls[0], "query=Apple") {
		t.Fatalf("calls=%#v auth=%q", calls, auth)
	}
}

func TestIntrinioExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIntrinioExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "intrinio.search_companies", Input: map[string]any{"query": "AAPL"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"intrinio.search_companies", map[string]any{}},
		{"intrinio.lookup_company", map[string]any{}},
		{"intrinio.lookup_security", map[string]any{"identifier": "  "}},
		{"intrinio.get_security_stock_prices", map[string]any{}},
		{"intrinio.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestIntrinioExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIntrinioExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid token secret"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "intrinio.search_companies", Input: map[string]any{"query": "AAPL"}, Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
