package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const templatedocsTestCredentials = `{"apiKey":"templatedocs-secret"}`

type templatedocsUploadRecord struct {
	filename string
	body     []byte
	mimeType string
}

func newTemplatedocsTestExecutor(t *testing.T, handler http.HandlerFunc, upload *templatedocsUploadRecord) *templatedocsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTemplateDocsExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	if upload != nil {
		executor.upload = func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			upload.filename, upload.body, upload.mimeType = filename, body, mimeType
			return &models.FileRecord{ID: 21, Filename: filename, Size: int64(len(body))}, nil
		}
	}
	return executor
}

func TestTemplateDocsActions(t *testing.T) {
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
		{action: "templatedocs.list_templates", input: map[string]any{"pageIndex": float64(2)}, wantPath: "/v1/templates", wantQuery: map[string]string{"pageIndex": "2"}, response: `{"templates":[]}`, wantKey: "templates"},
		{action: "templatedocs.get_template", input: map[string]any{"templateId": "t1"}, wantPath: "/v1/templates/t1", response: `{"id":"t1","name":"T1"}`, wantKey: "id"},
		{action: "templatedocs.update_template", input: map[string]any{"templateId": "t1", "name": "New"}, wantMethod: http.MethodPatch, wantPath: "/v1/templates/t1", wantBody: map[string]any{"name": "New"}, wantKey: "success"},
		{action: "templatedocs.delete_template", input: map[string]any{"templateId": "t1"}, wantMethod: http.MethodDelete, wantPath: "/v1/templates/t1", wantKey: "success"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTemplatedocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer templatedocs-secret" {
					t.Errorf("authorization = %q", got)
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
			}, nil)
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: templatedocsTestCredentials, Input: tc.input,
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

func TestTemplateDocsGenerateDocument(t *testing.T) {
	t.Parallel()

	upload := &templatedocsUploadRecord{}
	executor := newTemplatedocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/templates/t1/generate" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		output, _ := body["output"].(map[string]any)
		if output["format"] != "pdf" || output["filename"] != "report" {
			t.Errorf("output = %v", output)
		}
		w.Header().Set("content-type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4 content"))
	}, upload)

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "templatedocs.generate_document", Credentials: templatedocsTestCredentials,
		Input: map[string]any{"templateId": "t1", "data": map[string]any{"name": "Ada"}, "format": "pdf", "filename": "report"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	document, ok := out.(map[string]any)["document"].(map[string]any)
	if !ok {
		t.Fatalf("output = %v", out)
	}
	if document["name"] != "report.pdf" || document["mimeType"] != "application/pdf" || document["downloadUrl"] != "/v1/files/21" || document["sizeBytes"] != int64(16) {
		t.Fatalf("document = %v", document)
	}
	if string(upload.body) != "%PDF-1.4 content" {
		t.Fatalf("uploaded body = %q", upload.body)
	}
}

func TestTemplateDocsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTemplatedocsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"templatedocs-secret rejected"}}`))
	}, nil)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatedocs.get_template", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatedocs.update_template", Credentials: templatedocsTestCredentials, Input: map[string]any{"templateId": "t1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatedocs.get_template", Credentials: templatedocsTestCredentials, Input: map[string]any{"templateId": "t1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "templatedocs-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "templatedocs.unknown", Credentials: templatedocsTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
