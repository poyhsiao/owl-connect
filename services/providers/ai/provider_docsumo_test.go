package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const docsumoCredentials = `{"apiKey":"docsumo-secret"}`

func newDocsumoTestExecutor(t *testing.T, handler http.HandlerFunc) *DocsumoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &DocsumoExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestDocsumoActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   url.Values
		payload string
		check   func(*testing.T, map[string]any)
	}{
		{
			name:    "get account info",
			action:  "docsumo.get_account_info",
			method:  http.MethodGet,
			path:    "/api/v1/eevee/apikey/limit/",
			payload: `{"status":"success","data":{"email":"a@example.com","full_name":"A","user_id":"u1","monthly_doc_current":3,"monthly_doc_limit":100,"document_types":[{"title":"Invoice","value":"invoice"}]}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["email"] != "a@example.com" || out["monthlyDocLimit"] != 100 {
					t.Fatalf("account = %#v", out)
				}
				types := out["documentTypes"].([]any)
				if len(types) != 1 || types[0].(map[string]any)["value"] != "invoice" {
					t.Fatalf("documentTypes = %#v", types)
				}
			},
		},
		{
			name:   "list documents",
			action: "docsumo.list_documents",
			input: map[string]any{
				"view": "folder", "folderId": "f1", "limit": 20, "offset": 0, "docType": "invoice",
				"status": "processed", "query": "acme", "sortBy": "created_date.desc",
				"createdDateGte": "2026-01-01", "createdDateLte": "2026-02-01",
			},
			method: http.MethodGet,
			path:   "/api/v1/eevee/apikey/documents/all/",
			query: url.Values{
				"created_date": {"gte:2026-01-01", "lte:2026-02-01"}, "doc_type": {"invoice"}, "folder_id": {"f1"},
				"limit": {"20"}, "offset": {"0"}, "q": {"acme"}, "sort_by": {"created_date.desc"},
				"status": {"processed"}, "view": {"folder"},
			},
			payload: `{"status":"success","data":{"limit":20,"offset":0,"total":1,"documents":[{"doc_id":"d1","status":"processed","title":"Acme","approved_with_warnings":null,"preview_image":{"url":"https://img","width":10,"height":20},"time_dict":{"total_time":1.5}}]}}`,
			check: func(t *testing.T, out map[string]any) {
				docs := out["documents"].([]any)
				if len(docs) != 1 || docs[0].(map[string]any)["docId"] != "d1" {
					t.Fatalf("documents = %#v", docs)
				}
				if pagination := out["pagination"].(map[string]any); pagination["total"] != 1 {
					t.Fatalf("pagination = %#v", pagination)
				}
			},
		},
		{
			name:    "get document detail",
			action:  "docsumo.get_document_detail",
			input:   map[string]any{"docId": "d/1"},
			method:  http.MethodGet,
			path:    "/api/v1/eevee/apikey/documents/detail/d%2F1/",
			payload: `{"status":"success","data":{"doc_id":"d/1","document":{"data":{"total":10}},"pages":[{"page":1}],"type":"invoice","type_title":"Invoice"}}`,
			check: func(t *testing.T, out map[string]any) {
				doc := out["document"].(map[string]any)
				if doc["docId"] != "d/1" || doc["typeTitle"] != "Invoice" {
					t.Fatalf("document = %#v", doc)
				}
			},
		},
		{
			name:    "get extracted data",
			action:  "docsumo.get_extracted_data",
			input:   map[string]any{"docId": "d1"},
			method:  http.MethodGet,
			path:    "/api/v1/eevee/apikey/data/simplified/d1/",
			payload: `{"status":"success","data":{"invoice_number":"INV-1"}}`,
			check: func(t *testing.T, out map[string]any) {
				if data := out["extractedData"].(map[string]any); data["invoice_number"] != "INV-1" {
					t.Fatalf("extractedData = %#v", data)
				}
			},
		},
		{
			name:    "get documents summary",
			action:  "docsumo.get_documents_summary",
			method:  http.MethodGet,
			path:    "/api/v1/mew/apikey/documents/summary/",
			payload: `{"status":"success","data":{"disabled_doc_types":["passport"],"document":{"title":"Invoice","doc_type":"invoice","can_upload":true,"doc_counts":{"all":5}}}}`,
			check: func(t *testing.T, out map[string]any) {
				if out["disabledDocTypes"].([]any)[0] != "passport" {
					t.Fatalf("disabledDocTypes = %#v", out["disabledDocTypes"])
				}
				doc := out["documentType"].(map[string]any)
				if doc["canUpload"] != true || doc["counts"].(map[string]any)["all"] != 5 {
					t.Fatalf("documentType = %#v", doc)
				}
			},
		},
		{
			name:   "upload document from url",
			action: "docsumo.upload_document_from_url",
			input: map[string]any{
				"docType": "invoice", "fileUrl": "https://example.com/a.pdf", "userDocId": "ext-1",
				"docMetaData": map[string]any{"k": "v"}, "reviewToken": true, "password": "pw",
			},
			method:  http.MethodPost,
			path:    "/api/v1/eevee/apikey/upload/custom/",
			payload: `{"status":"success","data":{"doc_id":"d2","status":"uploaded","review_url":"https://review"}}`,
			check: func(t *testing.T, out map[string]any) {
				doc := out["document"].(map[string]any)
				if doc["docId"] != "d2" || doc["status"] != "uploaded" {
					t.Fatalf("document = %#v", doc)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newDocsumoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), tc.method, tc.path)
				}
				if got := r.URL.Query(); tc.query != nil && got.Encode() != tc.query.Encode() {
					t.Errorf("query = %q, want %q", got.Encode(), tc.query.Encode())
				}
				if r.Header.Get("apikey") != "docsumo-secret" {
					t.Errorf("apikey = %q", r.Header.Get("apikey"))
				}
				if tc.action == "docsumo.upload_document_from_url" {
					if err := r.ParseForm(); err != nil {
						t.Errorf("parse form: %v", err)
					}
					for key, want := range map[string]string{
						"file": "https://example.com/a.pdf", "file_type": "url", "type": "invoice",
						"user_doc_id": "ext-1", "review_token": "true", "password": "pw", "doc_meta_data": `{"k":"v"}`,
					} {
						if r.Form.Get(key) != want {
							t.Errorf("form[%s] = %q, want %q", key, r.Form.Get(key), want)
						}
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: docsumoCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out.(map[string]any))
		})
	}
}

func TestDocsumoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDocsumoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"limit docsumo-secret"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"docsumo.get_document_detail", nil},
		{"docsumo.get_extracted_data", map[string]any{"docId": ""}},
		{"docsumo.list_documents", map[string]any{"view": "folder"}},
		{"docsumo.list_documents", map[string]any{"view": "unknown"}},
		{"docsumo.list_documents", map[string]any{"limit": 21}},
		{"docsumo.list_documents", map[string]any{"status": "unknown"}},
		{"docsumo.list_documents", map[string]any{"createdDateGte": "2026/01/01"}},
		{"docsumo.upload_document_from_url", map[string]any{"docType": "invoice"}},
		{"docsumo.upload_document_from_url", map[string]any{"docType": "invoice", "fileUrl": "http://127.0.0.1/secret.pdf"}},
		{"docsumo.upload_document_from_url", map[string]any{"docType": "invoice", "fileUrl": "https://user:pass@example.com/a.pdf"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: docsumoCredentials, Input: tc.input,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "docsumo.get_account_info", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsumo.get_account_info", Credentials: docsumoCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "docsumo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad docsumo-secret"}`))
	})
	errorExecutor := &DocsumoExecutor{Client: errorServer.Client(), BaseURL: errorServer.URL}
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsumo.get_account_info", Credentials: docsumoCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "docsumo-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "docsumo.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
