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
	"app/services/providers/providertest"
)

const pandadocTestCredentials = `{"apiKey":"pandadoc-secret"}`

func newPandadocTestExecutor(t *testing.T, handler http.HandlerFunc) *pandadocExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPandadocExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPandadocActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
	}{
		{action: "pandadoc.list_contacts", input: map[string]any{"email": "a@example.com"}, wantPath: "/public/v1/contacts", wantQuery: "email=a%40example.com"},
		{action: "pandadoc.create_or_update_contact", input: map[string]any{"email": "new@example.com", "first_name": "Ada"}, wantMethod: http.MethodPost, wantPath: "/public/v1/contacts", wantBody: map[string]any{"first_name": "Ada"}},
		{action: "pandadoc.delete_contact", input: map[string]any{"contact_id": "C1"}, wantMethod: http.MethodDelete, wantPath: "/public/v1/contacts/C1"},
		{action: "pandadoc.list_templates", input: map[string]any{"page": 1, "tag": []any{"sales"}}, wantPath: "/public/v1/templates", wantQuery: "page=1&tag=sales"},
		{action: "pandadoc.get_template_details", input: map[string]any{"template_id": "T1"}, wantPath: "/public/v1/templates/T1/details"},
		{action: "pandadoc.create_template", input: map[string]any{"name": "NDA", "content": map[string]any{"placeholder": true}}, wantMethod: http.MethodPost, wantPath: "/public/v1/templates", wantBody: map[string]any{"name": "NDA"}},
		{action: "pandadoc.delete_template", input: map[string]any{"template_id": "T1"}, wantMethod: http.MethodDelete, wantPath: "/public/v1/templates/T1"},
		{action: "pandadoc.list_document_folders", input: map[string]any{"count": 10}, wantPath: "/public/v1/documents/folders", wantQuery: "count=10"},
		{action: "pandadoc.create_folder", input: map[string]any{"name": "Contracts"}, wantMethod: http.MethodPost, wantPath: "/public/v1/documents/folders", wantBody: map[string]any{"name": "Contracts"}},
		{action: "pandadoc.get_document_details", input: map[string]any{"document_id": "D1"}, wantPath: "/public/v1/documents/D1/details"},
		{action: "pandadoc.create_webhook", input: map[string]any{"name": "hook", "url": "https://example.com/hook", "triggers": []any{"document_state_changed"}}, wantMethod: http.MethodPost, wantPath: "/public/v1/webhook-subscriptions"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPandadocTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.action == "pandadoc.create_or_update_contact" && r.Method == http.MethodGet {
					_, _ = w.Write([]byte(`{"results":[]}`))
					return
				}
				method := tc.wantMethod
				if method == "" {
					method = http.MethodGet
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "API-Key pandadoc-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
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
				_, _ = w.Write([]byte(`{"results":[],"count":0,"next":null,"previous":null}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pandadocTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestPandadocUpdateExistingContact(t *testing.T) {
	t.Parallel()

	patched := false
	executor := newPandadocTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/public/v1/contacts" {
			_, _ = w.Write([]byte(`{"results":[{"id":"C1","email":"Ada@Example.com"}]}`))
			return
		}
		if r.Method == http.MethodPatch && r.URL.Path == "/public/v1/contacts/C1" {
			patched = true
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["first_name"] != "Ada" {
				t.Errorf("body = %v", body)
			}
			_, _ = w.Write([]byte(`{"id":"C1"}`))
			return
		}
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
	})
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pandadoc.create_or_update_contact", Credentials: pandadocTestCredentials,
		Input: map[string]any{"email": "ada@example.com", "first_name": "Ada"},
	}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !patched {
		t.Fatal("expected PATCH of existing contact")
	}
}

func TestPandadocFileUpload(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/public/v1/documents" || r.URL.RawQuery != "upload" {
			t.Errorf("request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile: %v", err)
		} else {
			content, _ := io.ReadAll(file)
			if string(content) != "pdf-bytes" {
				t.Errorf("uploaded content = %q", content)
			}
		}
		var data map[string]any
		_ = json.Unmarshal([]byte(r.FormValue("data")), &data)
		if data["name"] != "Contract" {
			t.Errorf("data = %v", data)
		}
		_, _ = w.Write([]byte(`{"id":"D1"}`))
	})
	executor := NewPandadocExecutor(func(_ context.Context, _ *models.RuntimeToken, _ int64) (*models.FileRecord, []byte, error) {
		return &models.FileRecord{Filename: "contract.pdf"}, []byte("pdf-bytes"), nil
	})
	executor.client, executor.baseURL = server.Client(), server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pandadoc.create_document_from_file", Credentials: pandadocTestCredentials,
		Token: &models.RuntimeToken{},
		Input: map[string]any{"name": "Contract", "file": map[string]any{"fileId": "7"}},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
}

func TestPandadocValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPandadocTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"pandadoc-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pandadoc.list_contacts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pandadoc.delete_contact", Credentials: pandadocTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pandadoc.create_template", Credentials: pandadocTestCredentials, Input: map[string]any{"name": "NDA"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pandadoc.list_contacts", Credentials: pandadocTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pandadoc-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pandadoc.unknown", Credentials: pandadocTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPandadocTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pandadoc.list_contacts", Credentials: pandadocTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
