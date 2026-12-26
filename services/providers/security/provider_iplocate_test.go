package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestIPLocateExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var body string
	var header string
	executor := NewIPLocateExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		header = r.Header.Get("X-API-Key")
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			body = string(raw)
		}
		_, _ = io.WriteString(w, `{"ip":"8.8.8.8","country_code":"US"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"iplocate.lookup_ip", map[string]any{"ip": "8.8.8.8", "include": []any{"asn"}}},
		{"iplocate.lookup_self", map[string]any{}},
		{"iplocate.batch_lookup", map[string]any{"ipAddresses": []any{"8.8.8.8"}}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if header != "secret" || len(calls) != 3 || body != `["8.8.8.8"]` {
		t.Fatalf("calls=%#v body=%q header=%q", calls, body, header)
	}
}

func TestIPLocateExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIPLocateExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "iplocate.lookup_ip", Input: map[string]any{"ip": "8.8.8.8"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, input := range []map[string]any{
		{},
		{"ip": "not-an-ip"},
		{"ipAddresses": []any{"bad"}},
		{"ipAddresses": "8.8.8.8"},
	} {
		action := "iplocate.lookup_ip"
		if _, ok := input["ipAddresses"]; ok {
			action = "iplocate.batch_lookup"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "iplocate.unknown", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestIPLocateExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIPLocateExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"invalid key secret"}`)
	}).Client()

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "iplocate.lookup_self", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
