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

func TestLeadboxerExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, query, apiKey string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		last = recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("x-api-key")}
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/v1/ip-lookup", "/v1/domain-lookup":
			_, _ = io.WriteString(w, `{"organizationName":"Acme","organizationDomain":"acme.com"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"missing"}`)
		}
	})
	executor := NewLeadboxerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"lb-secret"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadboxer.lookup_domain", Credentials: credentials,
		Input: map[string]any{"domain": "ACME.com", "datasetId": "ds-1"},
	})
	if err != nil {
		t.Fatalf("lookup_domain: %v", err)
	}
	if last.method != http.MethodGet || last.apiKey != "lb-secret" || last.path != "/v1/domain-lookup" {
		t.Fatalf("request = %#v", last)
	}
	if last.query != "datasetId=ds-1&domain=acme.com" {
		t.Fatalf("query = %q", last.query)
	}
	if out.(map[string]any)["organizationName"] != "Acme" {
		t.Fatalf("out = %#v", out)
	}

	last = recorded{}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadboxer.lookup_ip", Credentials: credentials,
		Input: map[string]any{"ip": "203.0.113.10"},
	})
	if err != nil {
		t.Fatalf("lookup_ip: %v", err)
	}
	if last.path != "/v1/ip-lookup" || last.query != "ip=203.0.113.10" {
		t.Fatalf("request = %#v", last)
	}

	for _, input := range []map[string]any{
		{"domain": "https://www.acme.com"},
		{"domain": "www.acme.com"},
		{"ip": "not-an-ip"},
		{},
	} {
		action := "leadboxer.lookup_domain"
		if _, ok := input["ip"]; ok {
			action = "leadboxer.lookup_ip"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: credentials, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadboxer.lookup_ip", Credentials: credentials, Input: map[string]any{"ip": "bad"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "leadboxer.lookup_ip"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadboxer.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = io.WriteString(w, `{"detail":"no credits for lb-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadboxer.lookup_ip", Credentials: credentials, Input: map[string]any{"ip": "203.0.113.10"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "lb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
