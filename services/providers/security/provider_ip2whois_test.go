package security

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func ip2whoisTestExecutor(t *testing.T, handler http.HandlerFunc) *ip2whoisExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIp2whoisExecutor()
	executor.client = server.Client()
	executor.baseURL, executor.hostedDomainsBase = server.URL, server.URL

	return executor
}

func ip2whoisExecute(executor *ip2whoisExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestIp2whoisExecutorLookupDomain(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := ip2whoisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"domain":"example.com","status":"active"}`)
	})

	out, err := ip2whoisExecute(executor, "ip2whois.lookup_domain", map[string]any{"domain": "example.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("key") != "secret" || lastQuery.Get("domain") != "example.com" || lastQuery.Get("format") != "json" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["domain"] != "example.com" {
		t.Fatalf("output = %#v", out)
	}
}

func TestIp2whoisExecutorLookupHostedDomains(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := ip2whoisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/domains" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"ip":"1.2.3.4","page":2,"domains":["a.com"]}`)
	})

	if _, err := ip2whoisExecute(executor, "ip2whois.lookup_hosted_domains", map[string]any{"ip": "1.2.3.4", "page": 2}, `{"apiKey":"secret"}`); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("ip") != "1.2.3.4" || lastQuery.Get("page") != "2" || lastQuery.Get("format") != "json" {
		t.Fatalf("query = %v", lastQuery)
	}
}

func TestIp2whoisExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := ip2whoisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"domain": ""}, {"domain": 42}} {
		_, err := ip2whoisExecute(executor, "ip2whois.lookup_domain", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, input := range []map[string]any{{}, {"ip": ""}, {"ip": "1.2.3.4", "page": 0}, {"ip": "1.2.3.4", "page": 1.5}} {
		_, err := ip2whoisExecute(executor, "ip2whois.lookup_hosted_domains", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ip2whois.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestIp2whoisExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"invalid key", http.StatusOK, `{"error":{"error_code":10001,"error_message":"invalid key"}}`, "provider_error"},
		{"invalid domain", http.StatusOK, `{"error":{"error_code":10006,"error_message":"invalid domain"}}`, "invalid_input"},
		{"unknown error", http.StatusOK, `{"error":{"error_code":99999,"error_message":"boom"}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{}`, "rate_limited"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := ip2whoisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := ip2whoisExecute(executor, "ip2whois.lookup_domain", map[string]any{"domain": "example.com"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestIp2whoisExecutorTextResponse(t *testing.T) {
	t.Parallel()
	executor := ip2whoisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `plain text`)
	})

	out, err := ip2whoisExecute(executor, "ip2whois.lookup_domain", map[string]any{"domain": "example.com"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if out != "plain text" {
		t.Fatalf("output = %#v", out)
	}
}

func TestIp2whoisExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := ip2whoisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := ip2whoisExecute(executor, "ip2whois.lookup_domain", map[string]any{"domain": "example.com"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
