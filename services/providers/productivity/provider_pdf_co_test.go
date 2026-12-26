package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const pdfCOTestCredentials = `{"apiKey":"pdfcosecret"}`

func newPDFCOTestExecutor(t *testing.T, handler http.HandlerFunc, upload providers.TransitUploader) *pdfCOExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPDFCOExecutor(upload)
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPDFCOActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		wantPath string
		wantBody string
	}{
		{"balance", "pdf_co.get_account_balance", nil, "/v1/account/credit/balance", ""},
		{"html to pdf", "pdf_co.html_to_pdf", map[string]any{"html": "<p>hi</p>", "paperSize": "A4"}, "/v1/pdf/convert/from/html", "papersize"},
		{"url to pdf", "pdf_co.url_to_pdf", map[string]any{"url": "https://example.com"}, "/v1/pdf/convert/from/url", "https://example.com"},
		{"pdf info", "pdf_co.get_pdf_info", map[string]any{"url": "https://example.com/a.pdf"}, "/v1/pdf/info", "https://example.com/a.pdf"},
		{"merge", "pdf_co.merge_pdfs", map[string]any{"urls": []any{"https://a.pdf", "https://b.pdf"}}, "/v1/pdf/merge", "https://a.pdf, https://b.pdf"},
		{"split", "pdf_co.split_pdf", map[string]any{"url": "https://a.pdf", "pages": "1-2"}, "/v1/pdf/split", "1-2"},
		{"compress", "pdf_co.compress_pdf", map[string]any{"url": "https://a.pdf"}, "/v2/pdf/compress", "async"},
		{"pdf to text", "pdf_co.pdf_to_text", map[string]any{"url": "https://a.pdf", "lineGrouping": true}, "/v1/pdf/convert/to/text", "linegrouping"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPDFCOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "pdfcosecret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.wantBody != "" && tc.name != "pdf info" {
					requestBody, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(requestBody), tc.wantBody) {
						t.Errorf("request body = %s, want %q", requestBody, tc.wantBody)
					}
				}
				if tc.name == "balance" {
					_, _ = w.Write([]byte(`{"credits":42,"status":"ok"}`))
					return
				}
				if tc.name == "pdf info" {
					_, _ = w.Write([]byte(`{"pageCount":3,"title":"Doc","status":"ok"}`))
					return
				}
				_, _ = w.Write([]byte(`{"url":"https://files.example/out.pdf","status":"ok","credits":1}`))
			}, nil)
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pdfCOTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
			if tc.name == "pdf info" && resultString(result) == "" {
				t.Fatal("empty pdf info result")
			}
		})
	}
}

func TestPDFCOTransitAndErrors(t *testing.T) {
	t.Parallel()

	upload := func(_ context.Context, _ *models.RuntimeToken, name string, body []byte, _ string) (*models.FileRecord, error) {
		if name != "out.pdf" || string(body) != "pdf-data" {
			t.Errorf("upload = %s %q", name, body)
		}
		return &models.FileRecord{ID: 9, Filename: name}, nil
	}
	executor := newPDFCOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/files/out.pdf" && r.Header.Get("x-api-key") != "pdfcosecret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad pdfcosecret"}`))
			return
		}
		switch r.URL.Path {
		case "/v1/pdf/convert/from/html":
			_, _ = w.Write([]byte(`{"url":"http://` + r.Host + `/files/out.pdf","status":"ok"}`))
		case "/files/out.pdf":
			w.Header().Set("content-type", "application/pdf")
			_, _ = w.Write([]byte("pdf-data"))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"bad input"}`))
		}
	}, upload)

	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pdf_co.html_to_pdf", Credentials: pdfCOTestCredentials, Input: map[string]any{"html": "<p>hi</p>", "name": "out.pdf"},
	})
	if err != nil {
		t.Fatalf("html_to_pdf: %v", err)
	}
	if result.(map[string]any)["transitFile"].(map[string]any)["fileId"] != int64(9) {
		t.Fatalf("result = %v", result)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_co.html_to_pdf", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_co.html_to_pdf", Credentials: pdfCOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_co.merge_pdfs", Credentials: pdfCOTestCredentials, Input: map[string]any{"urls": []any{"https://a.pdf"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_co.unknown", Credentials: pdfCOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPDFCOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	}, nil)
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_co.get_account_balance", Credentials: pdfCOTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	unauthorized := newPDFCOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key pdfcosecret"}`))
	}, nil)
	_, err = unauthorized.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_co.get_account_balance", Credentials: pdfCOTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pdfcosecret") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func resultString(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
