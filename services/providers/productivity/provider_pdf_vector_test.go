package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pdfVectorTestCredentials = `{"apiKey":"pdfvectorsecret"}`

func newPDFVectorTestExecutor(t *testing.T, handler http.HandlerFunc) *pdfVectorExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPDFVectorExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPDFVectorActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		wantPath string
	}{
		{"parse", "pdf_vector.parse_document", map[string]any{"documentUrl": "https://a.com/doc.pdf", "includePages": true}, "/document/parse"},
		{"ask", "pdf_vector.ask_document", map[string]any{"documentUrl": "https://a.com/doc.pdf", "question": "What is total?"}, "/document/ask"},
		{"extract", "pdf_vector.extract_document", map[string]any{"documentUrl": "https://a.com/doc.pdf", "prompt": "extract", "schema": map[string]any{"type": "object"}}, "/document/extract"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPDFVectorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if r.Header.Get("Authorization") != "Bearer pdfvectorsecret" || r.Header.Get("x-pdfvector-source") != "oomol-connector" {
					t.Errorf("headers = %v", r.Header)
				}
				_, _ = w.Write([]byte(`{"json":{"result":"ok"}}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pdfVectorTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if result.(map[string]any)["json"] == nil {
				t.Fatalf("result = %v", result)
			}
		})
	}
}

func TestPDFVectorValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPDFVectorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"json":{"message":"bad pdfvectorsecret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_vector.parse_document", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_vector.parse_document", Credentials: pdfVectorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_vector.extract_document", Credentials: pdfVectorTestCredentials, Input: map[string]any{"documentUrl": "https://a.com/x.pdf", "prompt": "p"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_vector.unknown", Credentials: pdfVectorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pdf_vector.parse_document", Credentials: pdfVectorTestCredentials,
		Input: map[string]any{"documentUrl": "https://a.com/x.pdf"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "pdfvectorsecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPDFVectorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pdf_vector.parse_document", Credentials: pdfVectorTestCredentials,
		Input: map[string]any{"documentUrl": "https://a.com/x.pdf"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
