package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const whoisfreaksTestCredentials = `{"apiKey":"whois-secret"}`

func newWhoisfreaksTestExecutor(t *testing.T, handler http.HandlerFunc) *whoisfreaksExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWhoisfreaksExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWhoisfreaksActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotQuery string
	executor := newWhoisfreaksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		switch gotPath {
		case "/v1.0/domain/availability":
			_, _ = w.Write([]byte(`{"domain_available_response":[{"domain":"example.com","available":false}]}`))
		case "/v2.0/whois/live":
			_, _ = w.Write([]byte(`{"domainName":"example.com"}`))
		case "/v1.0/subdomains":
			_, _ = w.Write([]byte(`{"domain":"example.com","subdomains":["a.example.com"],"current_page":2,"total_pages":3,"total_records":9}`))
		case "/v1.0/ip-whois":
			_, _ = w.Write([]byte(`{"ip":"1.2.3.4"}`))
		case "/v2.0/asn-whois":
			_, _ = w.Write([]byte(`{"asn":"AS123"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "whoisfreaks.check_domain_availability",
		Input:       map[string]any{"domain": "example.com", "sug": true, "count": 2},
		Credentials: whoisfreaksTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "apiKey=whois-secret") || !strings.Contains(gotQuery, "format=json") ||
		!strings.Contains(gotQuery, "sug=true") || len(out.(map[string]any)["availability"].([]any)) != 1 {
		t.Fatalf("check_domain_availability: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whoisfreaks.get_domain_whois", Input: map[string]any{"domainName": "example.com"},
		Credentials: whoisfreaksTestCredentials,
	})
	if err != nil || out.(map[string]any)["whois"].(map[string]any)["domainName"] != "example.com" {
		t.Fatalf("get_domain_whois: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whoisfreaks.list_subdomains", Input: map[string]any{"domain": "example.com", "page": 2},
		Credentials: whoisfreaksTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "page=2") ||
		len(out.(map[string]any)["subdomains"].([]any)) != 1 ||
		out.(map[string]any)["pagination"].(map[string]any)["totalRecords"] != float64(9) {
		t.Fatalf("list_subdomains: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whoisfreaks.get_ip_whois", Input: map[string]any{"ip": "1.2.3.4"},
		Credentials: whoisfreaksTestCredentials,
	})
	if err != nil || out.(map[string]any)["ipWhois"].(map[string]any)["ip"] != "1.2.3.4" {
		t.Fatalf("get_ip_whois: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whoisfreaks.get_asn_whois", Input: map[string]any{"asn": "AS123"},
		Credentials: whoisfreaksTestCredentials,
	})
	if err != nil || out.(map[string]any)["asnWhois"].(map[string]any)["asn"] != "AS123" {
		t.Fatalf("get_asn_whois: out=%#v err=%v", out, err)
	}
}

func TestWhoisfreaksValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWhoisfreaksTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad whois-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whoisfreaks.get_ip_whois", Input: map[string]any{"ip": "1.2.3.4"},
		Credentials: whoisfreaksTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "whois-secret") {
		t.Fatalf("secret leaked or no error: %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "whoisfreaks.get_ip_whois", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "whoisfreaks.unknown", Credentials: whoisfreaksTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
