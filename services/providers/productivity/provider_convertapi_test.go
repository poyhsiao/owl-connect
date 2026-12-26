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

const convertapiTestCredentials = `{"apiKey":"convertapi-secret"}`

func newConvertapiTestExecutor(t *testing.T, handler http.HandlerFunc) *convertapiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewConvertapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestConvertapiConvertPdfToDocx(t *testing.T) {
	t.Parallel()

	executor := newConvertapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/convert/pdf/to/docx" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer convertapi-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		if r.Form.Get("File") != "https://example.com/input.pdf" || r.Form.Get("StoreFile") != "true" || r.Form.Get("PageRange") != "1-2" {
			t.Errorf("form = %v", r.Form)
		}
		_, _ = io.WriteString(w, `{"ConversionCost":1,"Files":[{"FileName":"out.docx","FileExt":"docx","FileSize":42,"FileId":"f1","Url":"https://example.com/out.docx"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "convertapi.convert_pdf_to_docx",
		Input: map[string]any{
			"fileUrl":   "https://example.com/input.pdf",
			"pageRange": "1-2",
		},
		Credentials: convertapiTestCredentials,
	})
	if err != nil {
		t.Fatalf("convert_pdf_to_docx: %v", err)
	}
	payload := out.(map[string]any)
	if payload["conversionCost"] != 1 {
		t.Fatalf("payload = %#v", payload)
	}
	files := payload["files"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["fileName"] != "out.docx" {
		t.Fatalf("files = %#v", files)
	}
}

func TestConvertapiValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newConvertapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"Message":"convertapi-secret failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"convertapi.convert_pdf_to_docx", nil, convertapiTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"convertapi.convert_pdf_to_docx", map[string]any{"fileUrl": "http://127.0.0.1/secret.pdf"}, convertapiTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"convertapi.convert_pdf_to_docx", map[string]any{"fileUrl": "https://example.com/input.pdf"}, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "convertapi.convert_pdf_to_docx", Input: map[string]any{"fileUrl": "https://example.com/input.pdf"}, Credentials: convertapiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "convertapi-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
