package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const pdfAPIIOTestCredentials = `{"apiKey":"pdfapiiosecret"}`

func newPDFAPIIOTestExecutor(t *testing.T, handler http.HandlerFunc, upload providers.TransitUploader) *pdfAPIIOExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPDFAPIIOExecutor(upload)
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPDFAPIIOActions(t *testing.T) {
	t.Parallel()

	upload := func(_ context.Context, _ *models.RuntimeToken, name string, body []byte, mimeType string) (*models.FileRecord, error) {
		if name != "tpl1.pdf" || string(body) != "pdf-bytes" || mimeType != "application/pdf" {
			t.Errorf("upload = %s %q %s", name, body, mimeType)
		}
		return &models.FileRecord{ID: 77, Filename: name}, nil
	}
	executor := newPDFAPIIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/download/tpl1.pdf" {
			if got := r.Header.Get("Authorization"); got != "Bearer pdfapiiosecret" {
				t.Errorf("authorization = %q", got)
			}
		}
		switch r.URL.Path {
		case "/api/templates":
			_, _ = w.Write([]byte(`[{"id":"tpl1","name":"Invoice","type":"invoice","created_at":"2026-01-01","meta":{"a":1},"variables":[{"name":"total","type":"number"}]}]`))
		case "/api/templates/tpl1":
			_, _ = w.Write([]byte(`{"id":"tpl1","name":"Invoice","type":"invoice","created_at":"2026-01-01","team_name":"Team","team_id":"7","variables":[]}`))
		case "/api/templates/tpl1/pdf":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			_, _ = w.Write([]byte(`{"url":"http://` + r.Host + `/download/tpl1.pdf"}`))
		case "/download/tpl1.pdf":
			w.Header().Set("content-type", "application/pdf")
			_, _ = w.Write([]byte("pdf-bytes"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}, upload)

	list, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.list_templates", Credentials: pdfAPIIOTestCredentials})
	if err != nil {
		t.Fatalf("list_templates: %v", err)
	}
	templates := list.(map[string]any)["templates"].([]any)
	if len(templates) != 1 || templates[0].(map[string]any)["id"] != "tpl1" {
		t.Fatalf("templates = %v", templates)
	}

	detail, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.get_template", Credentials: pdfAPIIOTestCredentials, Input: map[string]any{"templateId": "tpl1"}})
	if err != nil {
		t.Fatalf("get_template: %v", err)
	}
	if detail.(map[string]any)["template"].(map[string]any)["teamName"] != "Team" {
		t.Fatalf("detail = %v", detail)
	}

	render, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pdf_api_io.render_pdf", Credentials: pdfAPIIOTestCredentials,
		Input: map[string]any{"templateId": "tpl1", "data": map[string]any{"total": 12}},
	})
	if err != nil {
		t.Fatalf("render_pdf: %v", err)
	}
	output := render.(map[string]any)
	if output["fileUrl"] == "" || output["transitFile"].(map[string]any)["fileId"] != int64(77) {
		t.Fatalf("render = %v", output)
	}
}

func TestPDFAPIIOValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPDFAPIIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid token pdfapiiosecret"}`))
	}, nil)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.list_templates", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.get_template", Credentials: pdfAPIIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.render_pdf", Credentials: pdfAPIIOTestCredentials, Input: map[string]any{"templateId": "tpl1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.unknown", Credentials: pdfAPIIOTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.list_templates", Credentials: pdfAPIIOTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "pdfapiiosecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPDFAPIIOTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	}, nil)
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pdf_api_io.list_templates", Credentials: pdfAPIIOTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
