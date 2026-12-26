package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const docparserTestCredentials = `{"apiKey":"dp-secret"}`

func newDocparserTestExecutor(t *testing.T, handler http.HandlerFunc) *docparserExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &docparserExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDocparserActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		method   string
		path     string
		input    map[string]any
		wantBody string
		response string
		wantKey  string
	}{
		{"docparser.ping", http.MethodGet, "/v1/ping", map[string]any{}, "", `{"msg":"pong"}`, "msg"},
		{"docparser.list_parsers", http.MethodGet, "/v1/parsers", map[string]any{}, "", `[{"id":"p1","label":"Invoice"}]`, "parsers"},
		{"docparser.get_parser_models", http.MethodGet, "/v1/parser/models/p1", map[string]any{"parserId": "p1"}, "", `[{"id":"m1","label":"Model"}]`, "models"},
		{"docparser.upload_document_by_content", http.MethodPost, "/v1/document/upload/p1", map[string]any{"parserId": "p1", "contentBase64": "aGVsbG8="}, "file_content=aGVsbG8%3D", `{"id":"doc1"}`, "documentId"},
		{"docparser.fetch_document_from_url", http.MethodPost, "/v2/document/fetch/p1", map[string]any{"parserId": "p1", "url": "https://example.com/a.pdf"}, "url=https%3A%2F%2Fexample.com%2Fa.pdf", `{"document_id":"doc2","message":"queued"}`, "documentId"},
		{"docparser.get_document_status", http.MethodGet, "/v2/document/status/p1/doc1", map[string]any{"parserId": "p1", "documentId": "doc1"}, "", `{"token":"t1"}`, "status"},
		{"docparser.get_document_result", http.MethodGet, "/v1/results/p1/doc1", map[string]any{"parserId": "p1", "documentId": "doc1"}, "", `[{"id":"r1","document_id":"doc1","amount":"10"}]`, "results"},
		{"docparser.get_multiple_document_results", http.MethodGet, "/v1/results/p1", map[string]any{"parserId": "p1", "limit": 5}, "", `[]`, "results"},
		{"docparser.reparse_documents", http.MethodPost, "/v1/document/reparse/p1", map[string]any{"parserId": "p1", "documentIds": []any{"doc1"}}, "document_ids%5B%5D=doc1", `{"total_reparsed":1}`, "totalReparsed"},
		{"docparser.reintegrate_documents", http.MethodPost, "/v1/document/reintegrate/p1", map[string]any{"parserId": "p1", "documentIds": "doc1"}, "document_ids%5B%5D=doc1", `{"total_reintegrate":1}`, "totalReintegrate"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDocparserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.Header.Get("api_key"); got != "dp-secret" {
					t.Errorf("api_key = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: docparserTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDocparserValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDocparserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad dp-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docparser.ping", Credentials: docparserTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "dp-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"docparser.fetch_document_from_url", map[string]any{"parserId": "p1", "url": "http://127.0.0.1/a.pdf"}},
		{"docparser.upload_document_by_content", map[string]any{"parserId": "p1", "contentBase64": "!!!"}},
		{"docparser.get_document_result", map[string]any{"parserId": "p1", "documentId": "doc1", "format": "xml"}},
		{"docparser.reparse_documents", map[string]any{"parserId": "p1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: docparserTestCredentials, Input: test.input,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docparser.ping", Credentials: "",
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
