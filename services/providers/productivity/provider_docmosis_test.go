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

const docmosisTestCredentials = `{"apiKey":"dm-secret"}`

func newDocmosisTestExecutor(t *testing.T, handler http.HandlerFunc) *docmosisExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &docmosisExecutor{client: server.Client(), baseURL: server.URL, allowCustomBaseURL: true}
}

func TestDocmosisActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action   string
		path     string
		input    map[string]any
		wantBody string
		response string
		wantKey  string
	}{
		{"docmosis.get_environment_summary", "/environment/summary", map[string]any{}, `"accessKey":"dm-secret"`, `{"succeeded":true,"accountEnvironmentSummary":{"ready":true}}`, "summary"},
		{"docmosis.check_environment_ready", "/environment/ready", map[string]any{}, `"accessKey":"dm-secret"`, `{"succeeded":true}`, "ready"},
		{"docmosis.list_templates", "/listTemplates", map[string]any{"includeDetail": true}, `"includeDetail":true`, `{"templateList":[{"name":"t1"}]}`, "templates"},
		{"docmosis.get_template_details", "/getTemplateDetails", map[string]any{"templateName": "t1"}, `"templateName":"t1"`, `{"succeeded":true,"templateDetails":{"name":"t1"}}`, "template"},
		{"docmosis.get_template_structure", "/getTemplateStructure", map[string]any{"templateName": "t1"}, `"templateName":"t1"`, `{"templateStructure":[]}`, "templateStructure"},
		{"docmosis.render_document", "/render", map[string]any{"templateName": "t1", "outputName": "out.pdf", "returnResultFileBase64": true}, `"streamResultInResponse":true`, `{"succeeded":true,"resultFile":"JVBERi0="}`, "resultFileBase64"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDocmosisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, test.path)
				}
				w.Header().Set("content-type", "application/json")
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, test.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: docmosisTestCredentials, Input: test.input,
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

func TestDocmosisValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDocmosisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"succeeded":false,"longMsg":"invalid dm-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docmosis.get_environment_summary", Credentials: docmosisTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "dm-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docmosis.render_document", Credentials: docmosisTestCredentials,
		Input: map[string]any{"templateName": "t1", "outputName": "out.pdf"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "docmosis.get_environment_summary", Credentials: `{"apiKey":"dm-secret","apiBaseUrl":"https://evil.example/api"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
