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

const docsautomatorTestCredentials = `{"apiKey":"da-secret"}`

func newDocsautomatorTestExecutor(t *testing.T, handler http.HandlerFunc) *docsautomatorExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &docsautomatorExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDocsautomatorActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		method   string
		path     string
		input    map[string]any
		status   int
		wantBody string
		response string
		wantKey  string
	}{
		{"docsautomator.create_document", http.MethodPost, "/createDocument", map[string]any{"docId": "doc1", "data": map[string]any{"a": 1}}, 200, `"docId":"doc1"`, `{"pdfUrl":"https://example.com/a.pdf"}`, "document"},
		{"docsautomator.create_document_async", http.MethodPost, "/createDocument", map[string]any{"docId": "doc1"}, 202, `"async":true`, `{"jobId":"job1"}`, "job"},
		{"docsautomator.get_document_job", http.MethodGet, "/job/job1", map[string]any{"jobId": "job1"}, 200, "", `{"jobId":"job1","status":"completed","result":{"pdfUrl":"https://example.com/a.pdf"}}`, "job"},
		{"docsautomator.get_queue_stats", http.MethodGet, "/queue/stats", map[string]any{}, 200, "", `{"waiting":1,"active":0,"completed":2,"failed":0,"delayed":0}`, "queue"},
		{"docsautomator.list_automations", http.MethodGet, "/automations", map[string]any{}, 200, "", `{"automations":[{"_id":"doc1","title":"A"}]}`, "automations"},
		{"docsautomator.get_automation", http.MethodGet, "/automation", map[string]any{"automationId": "doc1"}, 200, "", `{"automation":{"_id":"doc1"}}`, "automation"},
		{"docsautomator.list_template_placeholders", http.MethodGet, "/listPlaceholdersV2", map[string]any{"docId": "doc1"}, 200, "", `{"placeholders":{"name":["text"]}}`, "placeholders"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDocsautomatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer da-secret" {
					t.Errorf("Authorization = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: docsautomatorTestCredentials, Input: test.input,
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

func TestDocsautomatorValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDocsautomatorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"slow down da-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsautomator.get_queue_stats", Credentials: docsautomatorTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "da-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsautomator.get_automation", Credentials: docsautomatorTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docsautomator.get_queue_stats", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
