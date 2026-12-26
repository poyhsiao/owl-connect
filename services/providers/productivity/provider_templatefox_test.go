package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const templatefoxTestCredentials = `{"apiKey":"templatefox-secret"}`

func newTemplatefoxTestExecutor(t *testing.T, handler http.HandlerFunc) *templatefoxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTemplatefoxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTemplatefoxActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{action: "templatefox.get_account", wantPath: "/v1/account", response: `{"credits":50,"email":"dev@example.com"}`, wantKey: "account"},
		{action: "templatefox.list_templates", input: map[string]any{"kind": "pdf"}, wantPath: "/v1/templates", wantQuery: map[string]string{"kind": "pdf"}, response: `{"templates":[]}`, wantKey: "templates"},
		{action: "templatefox.get_template_fields", input: map[string]any{"templateId": "t1"}, wantPath: "/v1/templates/t1/fields", response: `[{"key":"name","label":"Name"}]`, wantKey: "fields"},
		{action: "templatefox.create_pdf", input: map[string]any{"templateId": "t12345678901", "data": map[string]any{"name": "Ada"}}, wantMethod: http.MethodPost, wantPath: "/v1/pdf/create", wantBody: map[string]any{"template_id": "t12345678901", "export_type": "url"}, response: `{"url":"https://example.com/a.pdf","filename":"a.pdf","credits_remaining":49,"expires_in":3600}`, wantKey: "url"},
		{action: "templatefox.create_image", input: map[string]any{"templateId": "t12345678901", "modifications": []any{map[string]any{"name": "logo", "imageUrl": "https://example.com/logo.png"}}}, wantMethod: http.MethodPost, wantPath: "/v1/image/create", response: `{"url":"https://example.com/a.png","filename":"a.png","credits_remaining":48,"expires_in":3600}`, wantKey: "url"},
		{action: "templatefox.merge_pdfs", input: map[string]any{"pdfUrls": []any{"https://example.com/a.pdf", "https://example.com/b.pdf"}}, wantMethod: http.MethodPost, wantPath: "/v1/pdf-tools/merge", response: `{"url":"https://example.com/merged.pdf","filename":"merged.pdf","credits_remaining":47,"expires_in":3600}`, wantKey: "url"},
		{action: "templatefox.extract_pdf_pages", input: map[string]any{"pdfUrl": "https://example.com/a.pdf", "pages": "1-2"}, wantMethod: http.MethodPost, wantPath: "/v1/pdf-tools/extract-pages", response: `{"url":"https://example.com/pages.pdf","filename":"pages.pdf","credits_remaining":46,"expires_in":3600}`, wantKey: "url"},
		{action: "templatefox.rotate_pdf", input: map[string]any{"pdfUrl": "https://example.com/a.pdf", "rotation": float64(90)}, wantMethod: http.MethodPost, wantPath: "/v1/pdf-tools/rotate", wantBody: map[string]any{"pdf_url": "https://example.com/a.pdf", "rotation": float64(90)}, response: `{"url":"https://example.com/rot.pdf","filename":"rot.pdf","credits_remaining":45,"expires_in":3600}`, wantKey: "url"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTemplatefoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "templatefox-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: templatefoxTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTemplatefoxValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTemplatefoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"templatefox-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatefox.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatefox.get_template_fields", Credentials: templatefoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatefox.rotate_pdf", Credentials: templatefoxTestCredentials, Input: map[string]any{"pdfUrl": "https://example.com/a.pdf", "rotation": float64(45)}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatefox.get_account", Credentials: templatefoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "templatefox-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatefox.unknown", Credentials: templatefoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
