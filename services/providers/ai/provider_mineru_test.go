package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mineruTestCredentials = `{"apiKey":"mineru-secret"}`

func TestMineruExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMineruExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}
	docURL := server.URL + "/doc.pdf"

	status, body = http.StatusOK, `{"code":0,"trace_id":"tr1","msg":"ok","data":{"task_id":"t1"}}`
	out, err := execute("mineru.create_extract_task", mineruTestCredentials, map[string]any{"url": docURL, "is_ocr": true})
	if err != nil {
		t.Fatalf("create_extract_task: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/api/v4/extract/task" || lastRequest.Header.Get("Authorization") != "Bearer mineru-secret" {
		t.Fatalf("create_extract_task = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if !strings.Contains(lastBody, `"is_ocr":true`) {
		t.Fatalf("create_extract_task body = %s", lastBody)
	}
	if out.(map[string]any)["task_id"] != "t1" {
		t.Fatalf("create_extract_task = %#v", out)
	}

	status, body = http.StatusOK, `{"code":0,"trace_id":"tr2","data":{"task_id":"t1","state":"done","full_zip_url":"https://mineru.net/zip/1","extract_progress":{"extracted_pages":2,"total_pages":2}}}`
	out, err = execute("mineru.get_extract_task", mineruTestCredentials, map[string]any{"task_id": "t1"})
	if err != nil {
		t.Fatalf("get_extract_task: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/extract/task/t1" {
		t.Fatalf("get_extract_task path = %s", lastRequest.URL.Path)
	}
	result, _ := out.(map[string]any)
	if result["state"] != "done" || result["extract_progress"].(map[string]any)["extracted_pages"] != 2 {
		t.Fatalf("get_extract_task = %#v", result)
	}

	status, body = http.StatusOK, `{"code":0,"trace_id":"tr3","data":{"batch_id":"b1"}}`
	out, err = execute("mineru.create_extract_batch", mineruTestCredentials, map[string]any{
		"files": []any{map[string]any{"url": docURL, "data_id": "d1"}}, "enable_formula": false,
	})
	if err != nil {
		t.Fatalf("create_extract_batch: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/extract/task/batch" || !strings.Contains(lastBody, `"data_id":"d1"`) {
		t.Fatalf("create_extract_batch = %s %s", lastRequest.URL.Path, lastBody)
	}
	if out.(map[string]any)["batch_id"] != "b1" {
		t.Fatalf("create_extract_batch = %#v", out)
	}

	status, body = http.StatusOK, `{"code":0,"trace_id":"tr4","data":{"batch_id":"b1","extract_result":[{"file_name":"doc.pdf","state":"done","data_id":"d1"}]}}`
	out, err = execute("mineru.get_extract_batch_results", mineruTestCredentials, map[string]any{"batch_id": "b1"})
	if err != nil {
		t.Fatalf("get_extract_batch_results: %v", err)
	}
	if lastRequest.URL.Path != "/api/v4/extract-results/batch/b1" {
		t.Fatalf("get_extract_batch_results path = %s", lastRequest.URL.Path)
	}
	if len(out.(map[string]any)["extract_result"].([]any)) != 1 {
		t.Fatalf("get_extract_batch_results = %#v", out)
	}

	status, body = http.StatusUnauthorized, `{"msg":"bad token mineru-secret"}`
	_, err = execute("mineru.get_extract_task", mineruTestCredentials, map[string]any{"task_id": "t1"})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mineru-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusOK, `{"code":-60018,"msg":"rate limited"}`
	_, err = execute("mineru.get_extract_task", mineruTestCredentials, map[string]any{"task_id": "t1"})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("mineru.get_extract_task", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("mineru.create_extract_task", mineruTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mineru.create_extract_batch", mineruTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
