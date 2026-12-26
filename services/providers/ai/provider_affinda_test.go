package ai

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const affindaTestCredentials = `{"apiKey":"test-key"}`

func newAffindaTestExecutor(t *testing.T, handler http.HandlerFunc) *affindaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAffindaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAffindaListOrganizations(t *testing.T) {
	t.Parallel()

	var authorization, accept string
	executor := newAffindaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, accept = r.Header.Get("Authorization"), r.Header.Get("accept")
		if r.Method != http.MethodGet || r.URL.Path != "/v3/organizations" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"identifier":"org_1","name":"Acme"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.list_organizations",
		Credentials: affindaTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_organizations: %v", err)
	}
	if authorization != "Bearer test-key" || accept != "application/json" {
		t.Fatalf("headers = authorization %q, accept %q", authorization, accept)
	}
	organizations := out.(map[string]any)["organizations"].([]any)
	if organizations[0].(map[string]any)["name"] != "Acme" {
		t.Fatalf("organizations = %#v", organizations)
	}
}

func TestAffindaCreateDocumentFromURL(t *testing.T) {
	t.Parallel()

	var form map[string][]string
	var contentType string
	executor := newAffindaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		contentType = r.Header.Get("content-type")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		form = r.MultipartForm.Value
		if r.Method != http.MethodPost || r.URL.Path != "/v3/documents" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"meta":{"identifier":"doc_1"},"data":{"total":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "affinda.create_document_from_url",
		Input: map[string]any{
			"url":       "https://example.com/file.pdf",
			"workspace": "ws_1",
			"wait":      true,
			"useOcr":    false,
			"llmHint":   "invoice",
		},
		Credentials: affindaTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_document_from_url: %v", err)
	}
	if contentType == "" || form["url"][0] != "https://example.com/file.pdf" || form["workspace"][0] != "ws_1" {
		t.Fatalf("form = %#v, content-type %q", form, contentType)
	}
	if form["wait"][0] != "true" || form["use_ocr"][0] != "false" || form["llm_hint"][0] != "invoice" {
		t.Fatalf("form booleans = %#v", form)
	}
	if _, ok := form["compact"]; ok {
		t.Fatalf("compact should be absent: %#v", form)
	}
	document := out.(map[string]any)["document"].(map[string]any)
	if document["meta"].(map[string]any)["identifier"] != "doc_1" {
		t.Fatalf("document = %#v", document)
	}
}

func TestAffindaListAndGetDocuments(t *testing.T) {
	t.Parallel()

	var listQuery string
	executor := newAffindaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/documents":
			listQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"results":[{"meta":{"identifier":"doc_1"}}],"count":1,"next":null,"previous":"https://api.affinda.com/v3/documents?offset=0"}`)
		case "/v3/documents/doc_1":
			if r.URL.RawQuery != "compact=true" {
				t.Errorf("get query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"meta":{"identifier":"doc_1"},"data":{"total":2}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "affinda.list_documents",
		Input: map[string]any{
			"offset": float64(2), "limit": float64(10), "workspace": "ws_1", "state": "uploaded",
			"tags": []any{float64(3), float64(4)}, "includeData": true, "search": "",
		},
		Credentials: affindaTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_documents: %v", err)
	}
	if listQuery != "include_data=true&limit=10&offset=2&state=uploaded&tags=3&tags=4&workspace=ws_1" {
		t.Fatalf("query = %q", listQuery)
	}
	payload := out.(map[string]any)
	if payload["count"] != float64(1) || payload["next"] != nil {
		t.Fatalf("payload = %#v", payload)
	}
	if payload["previous"] != "https://api.affinda.com/v3/documents?offset=0" {
		t.Fatalf("previous = %#v", payload["previous"])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.get_document",
		Input:       map[string]any{"identifier": "doc_1", "compact": true},
		Credentials: affindaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_document: %v", err)
	}
	if out.(map[string]any)["document"].(map[string]any)["data"].(map[string]any)["total"] != float64(2) {
		t.Fatalf("document = %#v", out)
	}
}

func TestAffindaErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusUnauthorized
	executor := newAffindaTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"errors":[{"detail":"bad token"}]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.list_organizations",
		Credentials: affindaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.list_organizations",
		Credentials: affindaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusBadRequest
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.list_organizations",
		Credentials: affindaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
}

func TestAffindaInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAffindaTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.get_document",
		Credentials: affindaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "affinda.list_organizations",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.list_organizations",
		Credentials: `{"apiKey":"test-key","apiBaseUrl":"https://evil.example.com"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "affinda.unknown",
		Credentials: affindaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAffindaDeleteAfterParseRequiresWait(t *testing.T) {
	t.Parallel()

	executor := newAffindaTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("request should not reach the provider")
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "affinda.create_document_from_url",
		Input: map[string]any{
			"url": "https://example.com/file.pdf", "workspace": "ws_1", "deleteAfterParse": true, "wait": false,
		},
		Credentials: affindaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
