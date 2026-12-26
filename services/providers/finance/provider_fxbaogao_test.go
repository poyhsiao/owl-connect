package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fxbaogaoTestExecutor(t *testing.T, handler http.HandlerFunc) *fxbaogaoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFxbaogaoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func fxbaogaoExecute(executor *fxbaogaoExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFxbaogaoSearchReports(t *testing.T) {
	t.Parallel()
	var method, path, authorization string
	var body []byte
	executor := fxbaogaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, authorization = r.Method, r.URL.Path, r.Header.Get("Authorization")
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"code":0,"data":[{"reportId":42,"title":"Q3"}]}`)
	})

	out, err := fxbaogaoExecute(executor, "fxbaogao.search_reports", map[string]any{"keywords": "AI"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/mofoun/agent/search" || authorization != "Bearer secret" {
		t.Fatalf("request = %s %s %q", method, path, authorization)
	}
	if string(body) != `{"keywords":"AI","orgNames":[],"pageNum":1}` {
		t.Fatalf("body = %s", body)
	}
	reports := out.(map[string]any)["reports"].([]any)
	report := reports[0].(map[string]any)
	if report["reportUrl"] != "https://www.fxbaogao.com/view?id=42" {
		t.Fatalf("report = %#v", report)
	}
}

func TestFxbaogaoGetPdfURL(t *testing.T) {
	t.Parallel()
	var query string
	executor := fxbaogaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/mofoun/agent/download" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"code":0,"data":{"pdfurl":"https://dr.fxbaogao.com/files/42.pdf"}}`)
	})

	out, err := fxbaogaoExecute(executor, "fxbaogao.get_pdf_url", map[string]any{"reportId": float64(42)}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if query != "reportId=42" {
		t.Fatalf("query = %s", query)
	}
	resources := out.(map[string]any)["resources"].([]any)
	if len(resources) != 1 || resources[0].(map[string]any)["url"] != "https://dr.fxbaogao.com/files/42.pdf" {
		t.Fatalf("resources = %#v", resources)
	}
}

func TestFxbaogaoInputValidation(t *testing.T) {
	t.Parallel()
	executor := fxbaogaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	_, err := fxbaogaoExecute(executor, "fxbaogao.get_paragraphs", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = fxbaogaoExecute(executor, "fxbaogao.get_pdf_url", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = fxbaogaoExecute(executor, "fxbaogao.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestFxbaogaoCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		executor := fxbaogaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("unexpected upstream call")
		})
		_, err := fxbaogaoExecute(executor, "fxbaogao.get_paragraphs", map[string]any{"reportId": float64(1)}, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"code":429,"msg":"limit"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"code":401,"msg":"bad key secret"}`, "provider_error"},
		{http.StatusOK, `{"code":500,"msg":"upstream failed"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := fxbaogaoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := fxbaogaoExecute(executor, "fxbaogao.get_paragraphs", map[string]any{"reportId": float64(1)}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
