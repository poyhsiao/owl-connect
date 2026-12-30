package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func erpnextTestCredentials(baseURL string) string {
	return `{"apiKey":"secret-erp-key","apiSecret":"secret-erp-secret","baseUrl":"` + baseURL + `"}`
}

func newErpnextTestExecutor(t *testing.T, handler http.HandlerFunc) (*erpnextExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewErpnextExecutor()
	executor.client = server.Client()

	return executor, erpnextTestCredentials(server.URL)
}

func TestErpnextDocumentActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotAuth string
	var gotQuery url.Values
	var gotBody map[string]any
	executor, credentials := newErpnextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		if r.ContentLength != 0 {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/Customer"):
			_, _ = io.WriteString(w, `{"data":[{"name":"C1"}]}`)
		case strings.HasSuffix(r.URL.Path, "/Customer/C1"):
			if r.Method == http.MethodDelete {
				_, _ = io.WriteString(w, `{}`)
			} else {
				_, _ = io.WriteString(w, `{"data":{"name":"C1"}}`)
			}
		default:
			_, _ = io.WriteString(w, `{"message":"ok"}`)
		}
	})

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "erpnext.get_logged_user", Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_logged_user: %v", err)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "erpnext.list_documents",
		Input:       map[string]any{"doctype": "Customer", "start": float64(5), "page_length": float64(10)},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("list_documents: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/resource/Customer" || gotQuery.Get("limit_start") != "5" || gotQuery.Get("limit_page_length") != "10" {
		t.Errorf("list_documents request = %s %s %v", gotMethod, gotPath, gotQuery)
	}
	if gotAuth != "token secret-erp-key:secret-erp-secret" {
		t.Errorf("auth = %q", gotAuth)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "erpnext.create_document",
		Input:       map[string]any{"doctype": "Customer", "data": map[string]any{"customer_name": "Ada"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create_document: %v", err)
	}
	if gotMethod != http.MethodPost || gotBody["customer_name"] != "Ada" {
		t.Errorf("create_document request = %s %#v", gotMethod, gotBody)
	}

	if _, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "erpnext.update_document",
		Input:       map[string]any{"doctype": "Customer", "name": "C1", "fields": map[string]any{"customer_name": "Ada2"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update_document: %v", err)
	}
	if gotMethod != http.MethodPut || gotPath != "/api/resource/Customer/C1" || gotBody["customer_name"] != "Ada2" {
		t.Errorf("update_document request = %s %s %#v", gotMethod, gotPath, gotBody)
	}
}

func TestErpnextMethodActions(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotQuery url.Values
	var gotBody map[string]any
	executor, credentials := newErpnextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query()
		if r.ContentLength != 0 {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		_, _ = io.WriteString(w, `{"message":7}`)
	})

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "erpnext.get_document_count",
		Input:       map[string]any{"doctype": "Customer"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_document_count: %v", err)
	}
	if gotPath != "/api/method/frappe.client.get_count" || gotQuery.Get("doctype") != "Customer" {
		t.Errorf("count request = %s %v", gotPath, gotQuery)
	}

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID:    "erpnext.get_document_value",
		Input:       map[string]any{"doctype": "Customer", "name": "C1", "fieldname": []any{"customer_name"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_document_value: %v", err)
	}
	if gotPath != "/api/method/frappe.client.get_value" || gotQuery.Get("fieldname") != `["customer_name"]` {
		t.Errorf("get_value request = %s %v", gotPath, gotQuery)
	}

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "erpnext.set_document_value",
		Input: map[string]any{
			"doctype": "Customer", "name": "C1", "fieldname": "customer_name", "value": "Ada",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("set_document_value: %v", err)
	}
	if gotPath != "/api/method/frappe.client.set_value" || gotBody["value"] != "Ada" {
		t.Errorf("set_value request = %s %#v", gotPath, gotBody)
	}
}

func TestErpnextValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor, credentials := newErpnextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{}}`)
	})

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "erpnext.get_document", Input: map[string]any{"doctype": "Customer"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "erpnext.get_logged_user", Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "erpnext.get_logged_user", Credentials: `{"apiKey":"k","apiSecret":"s"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "erpnext.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad, credentials := newErpnextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid token secret-erp-secret"}`)
	})
	_, err = bad.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "erpnext.get_logged_user", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-erp-secret") || strings.Contains(err.Error(), "secret-erp-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
