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

func ip2proxyTestExecutor(t *testing.T, handler http.HandlerFunc) *ip2proxyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIp2proxyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func ip2proxyExecute(executor *ip2proxyExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ip2proxy.lookup_ip",
		Input:       input,
		Credentials: credentials,
	})
}

func TestIp2proxyExecutorQueries(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := ip2proxyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"response":"OK","countryCode":"US","isProxy":"1"}`)
	})

	out, err := ip2proxyExecute(executor, map[string]any{"ip": "8.8.8.8", "package": "PX1"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("key") != "secret" || lastQuery.Get("ip") != "8.8.8.8" || lastQuery.Get("package") != "PX1" || lastQuery.Get("format") != "json" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok || result["response"] != "OK" {
		t.Fatalf("output = %#v", out)
	}
}

func TestIp2proxyExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := ip2proxyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{},
		{"ip": ""},
		{"ip": "8.8.8.8"},
		{"ip": "8.8.8.8", "package": ""},
		{"ip": 42, "package": "PX1"},
	} {
		_, err := ip2proxyExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ip2proxy.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestIp2proxyExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"invalid key", http.StatusOK, `{"response":"Invalid API key"}`, "provider_error"},
		{"no credit", http.StatusOK, `{"response":"No credit available"}`, "provider_error"},
		{"other response", http.StatusOK, `{"response":"Invalid IP address"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{}`, "provider_error"},
		{"rate limited", http.StatusTooManyRequests, `{}`, "rate_limited"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := ip2proxyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := ip2proxyExecute(executor, map[string]any{"ip": "8.8.8.8", "package": "PX1"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestIp2proxyExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json": `not json`,
		"array":    `[]`,
		"empty":    ``,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := ip2proxyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := ip2proxyExecute(executor, map[string]any{"ip": "8.8.8.8", "package": "PX1"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestIp2proxyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := ip2proxyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := ip2proxyExecute(executor, map[string]any{"ip": "8.8.8.8", "package": "PX1"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
