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

const elorusTestCredentials = `{"apiKey":"s3cr3t-key","organizationId":"org-7"}`

func newElorusTestExecutor(t *testing.T, handler http.HandlerFunc) *elorusExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewElorusExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestElorusActions(t *testing.T) {
	t.Parallel()

	var methods []string
	var authorization, organization, contactQuery string
	executor := newElorusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		authorization = r.Header.Get("authorization")
		organization = r.Header.Get("x-elorus-organization")
		if r.URL.Path == "/v1.2/contacts/" && r.Method == http.MethodGet {
			contactQuery = r.URL.Query().Get("search")
		}
		_, _ = io.WriteString(w, `{"id":"1"}`)
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"elorus.list_contacts", map[string]any{"search": "Ann", "page": 1}},
		{"elorus.get_contact", map[string]any{"id": "c1"}},
		{"elorus.create_contact", map[string]any{"data": map[string]any{"first_name": "Ann"}}},
		{"elorus.update_contact", map[string]any{"id": "c1", "data": map[string]any{"first_name": "Anne"}}},
		{"elorus.list_products", map[string]any{"active": true}},
		{"elorus.get_product", map[string]any{"id": "p1"}},
		{"elorus.create_product", map[string]any{"data": map[string]any{"name": "Widget"}}},
		{"elorus.update_product", map[string]any{"id": "p1", "data": map[string]any{"name": "Gadget"}}},
		{"elorus.list_invoices", map[string]any{"status": "paid"}},
		{"elorus.get_invoice", map[string]any{"id": "i1"}},
		{"elorus.create_invoice", map[string]any{"data": map[string]any{"number": "1"}}},
		{"elorus.update_invoice", map[string]any{"id": "i1", "data": map[string]any{"number": "2"}}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: elorusTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if len(methods) != 12 || authorization != "Token s3cr3t-key" || organization != "org-7" || contactQuery != "Ann" {
		t.Fatalf("methods=%v auth=%q org=%q query=%q", methods, authorization, organization, contactQuery)
	}
}

func TestElorusValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newElorusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"s3cr3t-key org-7 invalid"}`)
	})
	for _, invalid := range []string{"", "not-json", `{"apiKey":"k"}`, `{"apiKey":"k","organizationId":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elorus.list_contacts", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"elorus.get_contact", nil},
		{"elorus.create_contact", nil},
		{"elorus.list_contacts", map[string]any{"page": []any{"bad"}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: elorusTestCredentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elorus.unknown", Credentials: elorusTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elorus.list_contacts", Credentials: elorusTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") || strings.Contains(err.Error(), "org-7") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestElorusProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key","org":"org-7"}`)
	})
	proxy := NewElorusProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/v1.2/contacts/",
		Credentials: `{"apiKey":"s3cr3t-key","organizationId":"org-7","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") || strings.Contains(string(response.Body), "org-7") {
		t.Fatalf("proxy leaked secret: %s", response.Body)
	}
}
