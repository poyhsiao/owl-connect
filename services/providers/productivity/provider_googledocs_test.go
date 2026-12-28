package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const googledocsTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newGoogledocsTestExecutor(t *testing.T, handler http.HandlerFunc) *GoogledocsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoogledocsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestGoogledocsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "googledocs.export_document_as_pdf", input: map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "spreadsheet_id": "sheet1"}},
		{action: "googledocs.get_document_by_id", input: map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "id": "sample", "spreadsheet_id": "sheet1"}},
		{action: "googledocs.copy_document", input: map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "spreadsheet_id": "sheet1"}},
		{action: "googledocs.create_document", input: map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "spreadsheet_id": "sheet1", "title": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newGoogledocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing bearer auth: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: googledocsTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestGoogledocsTokenExchange(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
				t.Errorf("unexpected token exchange form: %v", r.Form)
			}
			if r.Form.Get("client_id") != "client-id" || r.Form.Get("client_secret") != "client-secret" {
				t.Errorf("unexpected client credentials: %v", r.Form)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"minted-secret"}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer minted-secret" {
			t.Errorf("missing exchanged bearer auth: %q", r.Header.Get("authorization"))
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	executor := NewGoogledocsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "googledocs.export_document_as_pdf",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + server.URL + `/oauth/token"}`,
		Input:       map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "spreadsheet_id": "sheet1"},
	})
	if err != nil {
		t.Fatalf("token exchange Execute failed: %v", err)
	}
	record, ok := result.(map[string]any)
	if !ok || record["ok"] != true {
		t.Fatalf("token exchange result = %#v", result)
	}

	badServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_description":"client-secret rejected"}`))
	})
	bad := NewGoogledocsExecutor()
	bad.client, bad.baseURL = badServer.Client(), badServer.URL
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "googledocs.export_document_as_pdf",
		Credentials: `{"clientId":"client-id","clientSecret":"client-secret","tokenUrl":"` + badServer.URL + `/oauth/token"}`,
		Input:       map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "spreadsheet_id": "sheet1"},
	})
	if err == nil || strings.Contains(err.Error(), "client-secret") {
		t.Fatalf("token exchange error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestGoogledocsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newGoogledocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "googledocs.export_document_as_pdf", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "googledocs.export_document_as_pdf", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "googledocs.copy_document", Credentials: googledocsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "googledocs" + ".unknown", Credentials: googledocsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newGoogledocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "googledocs.export_document_as_pdf", Credentials: googledocsTestCredentials, Input: map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "spreadsheet_id": "sheet1"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newGoogledocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "googledocs.export_document_as_pdf", Credentials: googledocsTestCredentials, Input: map[string]any{"documentId": "doc1", "document_id": "doc1", "file_id": "file1", "spreadsheet_id": "sheet1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
